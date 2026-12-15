package router

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/d7eeem/garage-webui-ng/store"
	"github.com/d7eeem/garage-webui-ng/utils"
)

// AdminClusters serves /admin/clusters: the Garage clusters an administrator
// adds, edits and removes in Settings. Like /admin/users it is guarded twice
// (isViewerAllowed denies /admin/, and every handler calls requireAdmin).
//
// Admin tokens only ever travel inward. A request may carry one; no response
// does, sealed or not (StoredCluster.AdminTokenEnc is `json:"-"`), nothing
// logs one, and a request body that fails to decode gets a flat "invalid
// request body" because the decoder can quote what it failed on.
type AdminClusters struct{}

// clusterAdminMu serializes changes, so two administrators saving at once
// cannot interleave a store write with another's registry reload.
var clusterAdminMu sync.Mutex

// storedClusterProblems holds, per stored cluster that could not be loaded,
// why not (a token that no longer opens, an ID taken by CLUSTERS_FILE).
var storedClusterProblems = struct {
	sync.Mutex
	m map[string]string
}{m: map[string]string{}}

// ReloadStoredClusters rebuilds the clusters added in Settings from the
// database and installs them, so a change takes effect without a restart. A
// cluster that cannot be loaded is left out of the switcher and reported on
// its row in Settings; it never stops the others or startup.
func ReloadStoredClusters(ctx context.Context) error {
	st := store.Default()
	if st == nil {
		return store.ErrNoStore
	}
	rows, err := st.ListClusters(ctx)
	if err != nil {
		return err
	}

	taken := map[string]bool{}
	for _, c := range utils.Clusters() {
		if c.Source != utils.SourceSettings {
			taken[c.ID] = true
		}
	}

	problems := map[string]string{}
	var loaded []*utils.Cluster
	for _, row := range rows {
		if taken[row.ID] {
			problems[row.ID] = "CLUSTERS_FILE also defines this ID, and that entry is the one in use"
			continue
		}
		token, err := store.OpenClusterToken(row.ID, row.AdminTokenEnc)
		if err != nil {
			problems[row.ID] = err.Error()
			continue
		}
		c, err := utils.BuildCluster(specFromRow(row, token), utils.SourceSettings, fmt.Sprintf("cluster %q", row.ID))
		if err != nil {
			problems[row.ID] = err.Error()
			continue
		}
		loaded = append(loaded, c)
	}
	utils.SetStoredClusters(loaded)

	storedClusterProblems.Lock()
	storedClusterProblems.m = problems
	storedClusterProblems.Unlock()
	for id, p := range problems {
		log.Printf("cluster %q from Settings is not loaded: %s", id, p)
	}
	return nil
}

func storedClusterProblem(id string) string {
	storedClusterProblems.Lock()
	defer storedClusterProblems.Unlock()
	return storedClusterProblems.m[id]
}

func specFromRow(row store.StoredCluster, token string) utils.ClusterSpec {
	return utils.ClusterSpec{
		ID:           row.ID,
		Name:         row.Name,
		AdminURL:     row.AdminURL,
		AdminToken:   token,
		S3URL:        row.S3URL,
		S3Region:     row.S3Region,
		S3PublicURL:  row.S3PublicURL,
		WebPublicURL: row.WebPublicURL,
	}
}

// forgetClusterCaches drops what is cached under a cluster's ID, so an edit
// or a removal is not undone by an hour-old bucket key.
func forgetClusterCaches(id string) {
	if utils.Cache != nil {
		utils.Cache.DeletePrefix("key:" + id + ":")
	}
}

// clusterView is one row of GET /admin/clusters.
type clusterView struct {
	ID           string     `json:"id"`
	Name         string     `json:"name"`
	Source       string     `json:"source"`
	Editable     bool       `json:"editable"`
	AdminURL     string     `json:"adminUrl"`
	S3URL        string     `json:"s3Url"`
	S3Region     string     `json:"s3Region"`
	S3PublicURL  string     `json:"s3PublicUrl"`
	WebPublicURL string     `json:"webPublicUrl"`
	Problem      string     `json:"problem,omitempty"`
	CreatedAt    *time.Time `json:"createdAt,omitempty"`
	UpdatedAt    *time.Time `json:"updatedAt,omitempty"`
	UpdatedBy    string     `json:"updatedBy,omitempty"`
}

func viewOfCluster(c *utils.Cluster) clusterView {
	return clusterView{
		ID:           c.ID,
		Name:         c.DisplayName(),
		Source:       c.Source,
		AdminURL:     c.GetAdminEndpoint(),
		S3URL:        c.GetS3Endpoint(),
		S3Region:     c.GetS3Region(),
		S3PublicURL:  publicURLOrEmpty(c),
		WebPublicURL: c.GetWebPublicURL(),
	}
}

func publicURLOrEmpty(c *utils.Cluster) string {
	if !c.IsSharingEnabled() {
		return ""
	}
	return c.GetS3PublicEndpoint()
}

func viewOfRow(row store.StoredCluster) clusterView {
	created, updated := row.CreatedAt, row.UpdatedAt
	return clusterView{
		ID:           row.ID,
		Name:         row.Name,
		Source:       utils.SourceSettings,
		Editable:     true,
		AdminURL:     row.AdminURL,
		S3URL:        row.S3URL,
		S3Region:     row.S3Region,
		S3PublicURL:  row.S3PublicURL,
		WebPublicURL: row.WebPublicURL,
		Problem:      storedClusterProblem(row.ID),
		CreatedAt:    &created,
		UpdatedAt:    &updated,
		UpdatedBy:    row.UpdatedBy,
	}
}

// GET /admin/clusters — every cluster: the primary and CLUSTERS_FILE ones
// read-only, then the ones added here, including any that failed to load.
func (a *AdminClusters) List(w http.ResponseWriter, r *http.Request) {
	if !requireAdmin(w, r) {
		return
	}
	st := requireStore(w)
	if st == nil {
		return
	}
	rows, err := st.ListClusters(r.Context())
	if err != nil {
		utils.ResponseError(w, err)
		return
	}

	out := []clusterView{}
	for _, c := range utils.Clusters() {
		if c.Source != utils.SourceSettings {
			out = append(out, viewOfCluster(c))
		}
	}
	for _, row := range rows {
		out = append(out, viewOfRow(row))
	}
	utils.ResponseSuccess(w, out)
}

// clusterRequest is the body of create, update and test. Name and the URLs
// are whole values; an empty AdminToken on update or test means "keep the
// stored one".
type clusterRequest struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	AdminURL     string `json:"adminUrl"`
	AdminToken   string `json:"adminToken"`
	S3URL        string `json:"s3Url"`
	S3Region     string `json:"s3Region"`
	S3PublicURL  string `json:"s3PublicUrl"`
	WebPublicURL string `json:"webPublicUrl"`
}

const clusterRequestMaxBytes = 16 << 10

func decodeClusterRequest(w http.ResponseWriter, r *http.Request) (clusterRequest, bool) {
	var body clusterRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, clusterRequestMaxBytes)).Decode(&body); err != nil {
		utils.ResponseErrorStatus(w, errors.New("invalid request body"), http.StatusBadRequest)
		return body, false
	}
	body.ID = strings.TrimSpace(body.ID)
	return body, true
}

func (b clusterRequest) spec(token string) utils.ClusterSpec {
	return utils.ClusterSpec{
		ID:           b.ID,
		Name:         b.Name,
		AdminURL:     b.AdminURL,
		AdminToken:   token,
		S3URL:        b.S3URL,
		S3Region:     b.S3Region,
		S3PublicURL:  b.S3PublicURL,
		WebPublicURL: b.WebPublicURL,
	}
}

// probeFailure turns a failed probe into the message a 422 carries.
func probeFailure(c *utils.Cluster, p utils.ProbeResult) error {
	switch p.Admin {
	case utils.ProbeUnreachable:
		return fmt.Errorf("cannot reach the admin API at %s", c.GetAdminEndpoint())
	case utils.ProbeTokenRefused:
		return fmt.Errorf("the admin API refused the token (HTTP %d)", p.AdminStatus)
	case utils.ProbeError:
		return fmt.Errorf("the admin API answered HTTP %d", p.AdminStatus)
	}
	if p.S3 != utils.ProbeOK {
		return fmt.Errorf("cannot reach the S3 API at %s", c.GetS3Endpoint())
	}
	return nil
}

// POST /admin/clusters/test — probe a cluster. With an "id" and nothing
// else it checks a configured cluster as it stands (any source); fields in
// the body replace that cluster's, which is how the edit form tests a change
// without retyping the token. Without an "id" every field is required.
func (a *AdminClusters) Test(w http.ResponseWriter, r *http.Request) {
	if !requireAdmin(w, r) {
		return
	}
	body, ok := decodeClusterRequest(w, r)
	if !ok {
		return
	}

	adminURL, token, s3URL := body.AdminURL, body.AdminToken, body.S3URL
	if body.ID != "" {
		base, err := clusterBase(r.Context(), body.ID)
		if err != nil {
			utils.ResponseErrorStatus(w, err, http.StatusBadRequest)
			return
		}
		adminURL = firstNonEmpty(adminURL, base.AdminURL)
		token = firstNonEmpty(token, base.AdminToken)
		s3URL = firstNonEmpty(s3URL, base.S3URL)
	}

	// Checked and normalized like a cluster being saved, under a placeholder
	// ID (the primary's own ID is not allowed for an added cluster).
	probe, err := utils.BuildCluster(utils.ClusterSpec{ID: "probe", AdminURL: adminURL, AdminToken: token, S3URL: s3URL}, utils.SourceSettings, "cluster")
	if err != nil {
		utils.ResponseErrorStatus(w, err, http.StatusBadRequest)
		return
	}
	utils.ResponseSuccess(w, utils.ProbeCluster(r.Context(), probe.GetAdminEndpoint(), probe.GetAdminKey(), probe.GetS3Endpoint()))
}

// clusterBase returns the current settings of any configured cluster, token
// included, for a test. A stored cluster that failed to load is read from the
// database; its token is only there if it still opens.
func clusterBase(ctx context.Context, id string) (utils.ClusterSpec, error) {
	if c := utils.ClusterByID(id); c != nil {
		if spec := c.Spec(); spec != nil {
			return *spec, nil
		}
		return utils.ClusterSpec{ID: c.ID, AdminURL: c.GetAdminEndpoint(), AdminToken: c.GetAdminKey(), S3URL: c.GetS3Endpoint()}, nil
	}
	st := store.Default()
	if st == nil {
		return utils.ClusterSpec{}, store.ErrNoStore
	}
	row, err := st.GetCluster(ctx, id)
	if err != nil {
		return utils.ClusterSpec{}, err
	}
	if row == nil {
		return utils.ClusterSpec{}, fmt.Errorf("unknown cluster %q", id)
	}
	token, err := store.OpenClusterToken(row.ID, row.AdminTokenEnc)
	if err != nil {
		token = ""
	}
	return specFromRow(*row, token), nil
}

func firstNonEmpty(a, b string) string {
	if strings.TrimSpace(a) != "" {
		return a
	}
	return b
}

// POST /admin/clusters — add a cluster. It must answer with the token before
// it is saved, so a typo never lands in the switcher.
func (a *AdminClusters) Create(w http.ResponseWriter, r *http.Request) {
	if !requireAdmin(w, r) {
		return
	}
	st := requireStore(w)
	if st == nil {
		return
	}
	body, ok := decodeClusterRequest(w, r)
	if !ok {
		return
	}

	cluster, err := utils.BuildCluster(body.spec(body.AdminToken), utils.SourceSettings, "cluster")
	if err != nil {
		utils.ResponseErrorStatus(w, err, http.StatusBadRequest)
		return
	}

	clusterAdminMu.Lock()
	defer clusterAdminMu.Unlock()

	if existing := utils.ClusterByID(cluster.ID); existing != nil {
		utils.ResponseErrorStatus(w, fmt.Errorf("the id %q is already in use", cluster.ID), http.StatusConflict)
		return
	}
	if err := saveProbed(r.Context(), cluster); err != nil {
		utils.ResponseErrorStatus(w, err, http.StatusUnprocessableEntity)
		return
	}

	row, err := sealedRow(cluster, sessionUsername(r))
	if err != nil {
		utils.ResponseError(w, err)
		return
	}
	if err := st.CreateCluster(r.Context(), row); err != nil {
		if errors.Is(err, store.ErrClusterExists) {
			utils.ResponseErrorStatus(w, fmt.Errorf("the id %q is already in use", cluster.ID), http.StatusConflict)
			return
		}
		utils.ResponseError(w, err)
		return
	}
	forgetClusterCaches(cluster.ID)
	if err := ReloadStoredClusters(r.Context()); err != nil {
		utils.ResponseError(w, err)
		return
	}
	log.Printf("cluster %q (%s) added by %s", cluster.ID, cluster.GetAdminEndpoint(), row.UpdatedBy)
	saved, err := st.GetCluster(r.Context(), cluster.ID)
	if err != nil || saved == nil {
		utils.ResponseError(w, fmt.Errorf("cannot read back cluster %q: %v", cluster.ID, err))
		return
	}
	utils.ResponseSuccess(w, viewOfRow(*saved))
}

// saveProbed refuses a cluster that does not answer, with the reason.
func saveProbed(ctx context.Context, c *utils.Cluster) error {
	p := utils.ProbeCluster(ctx, c.GetAdminEndpoint(), c.GetAdminKey(), c.GetS3Endpoint())
	return probeFailure(c, p)
}

func sealedRow(c *utils.Cluster, by string) (store.StoredCluster, error) {
	spec := c.Spec()
	enc, err := store.SealClusterToken(c.ID, spec.AdminToken)
	if err != nil {
		return store.StoredCluster{}, fmt.Errorf("cannot store the token: %w", err)
	}
	return store.StoredCluster{
		ID:            c.ID,
		Name:          c.Name,
		AdminURL:      spec.AdminURL,
		S3URL:         spec.S3URL,
		S3Region:      spec.S3Region,
		S3PublicURL:   spec.S3PublicURL,
		WebPublicURL:  spec.WebPublicURL,
		AdminTokenEnc: enc,
		UpdatedBy:     by,
	}, nil
}

// loadStoredRow resolves {id} to a cluster added in Settings: 403 for the
// primary or a CLUSTERS_FILE one (they are edited where they are defined),
// 404 for an unknown ID.
func loadStoredRow(w http.ResponseWriter, r *http.Request, st *store.Store) *store.StoredCluster {
	id := r.PathValue("id")
	row, err := st.GetCluster(r.Context(), id)
	if err != nil {
		utils.ResponseError(w, err)
		return nil
	}
	if row != nil {
		return row
	}
	if c := utils.ClusterByID(id); c != nil {
		where := "the CLUSTERS_FILE"
		if c.Source == utils.SourcePrimary {
			where = "garage.toml and the environment"
		}
		utils.ResponseErrorStatus(w, fmt.Errorf("cluster %q is defined in %s; change it there", id, where), http.StatusForbidden)
		return nil
	}
	utils.ResponseErrorStatus(w, store.ErrClusterNotFound, http.StatusNotFound)
	return nil
}

// PATCH /admin/clusters/{id} — change a cluster added in Settings. The ID
// stays; an empty adminToken keeps the stored one, if it still opens.
func (a *AdminClusters) Update(w http.ResponseWriter, r *http.Request) {
	if !requireAdmin(w, r) {
		return
	}
	st := requireStore(w)
	if st == nil {
		return
	}
	body, ok := decodeClusterRequest(w, r)
	if !ok {
		return
	}

	clusterAdminMu.Lock()
	defer clusterAdminMu.Unlock()

	row := loadStoredRow(w, r, st)
	if row == nil {
		return
	}
	token := strings.TrimSpace(body.AdminToken)
	if token == "" {
		old, err := store.OpenClusterToken(row.ID, row.AdminTokenEnc)
		if err != nil {
			utils.ResponseErrorStatus(w, fmt.Errorf("enter the admin token: %w", err), http.StatusBadRequest)
			return
		}
		token = old
	}
	body.ID = row.ID
	cluster, err := utils.BuildCluster(body.spec(token), utils.SourceSettings, "cluster")
	if err != nil {
		utils.ResponseErrorStatus(w, err, http.StatusBadRequest)
		return
	}
	if err := saveProbed(r.Context(), cluster); err != nil {
		utils.ResponseErrorStatus(w, err, http.StatusUnprocessableEntity)
		return
	}
	updated, err := sealedRow(cluster, sessionUsername(r))
	if err != nil {
		utils.ResponseError(w, err)
		return
	}
	if err := st.UpdateCluster(r.Context(), updated); err != nil {
		utils.ResponseError(w, err)
		return
	}
	forgetClusterCaches(row.ID)
	if err := ReloadStoredClusters(r.Context()); err != nil {
		utils.ResponseError(w, err)
		return
	}
	log.Printf("cluster %q changed by %s", row.ID, updated.UpdatedBy)
	saved, err := st.GetCluster(r.Context(), row.ID)
	if err != nil || saved == nil {
		utils.ResponseError(w, fmt.Errorf("cannot read back cluster %q: %v", row.ID, err))
		return
	}
	utils.ResponseSuccess(w, viewOfRow(*saved))
}

// DELETE /admin/clusters/{id} — remove a cluster added in Settings. Garage
// itself is untouched; this UI just stops managing it.
func (a *AdminClusters) Delete(w http.ResponseWriter, r *http.Request) {
	if !requireAdmin(w, r) {
		return
	}
	st := requireStore(w)
	if st == nil {
		return
	}

	clusterAdminMu.Lock()
	defer clusterAdminMu.Unlock()

	row := loadStoredRow(w, r, st)
	if row == nil {
		return
	}
	if err := st.DeleteCluster(r.Context(), row.ID); err != nil {
		utils.ResponseError(w, err)
		return
	}
	forgetClusterCaches(row.ID)
	if err := ReloadStoredClusters(r.Context()); err != nil {
		utils.ResponseError(w, err)
		return
	}
	log.Printf("cluster %q removed by %s", row.ID, sessionUsername(r))
	utils.ResponseSuccess(w, true)
}

// StoredClusterProblems returns, per cluster added in Settings that could not
// be loaded, why not. For -check-clusters.
func StoredClusterProblems() map[string]string {
	storedClusterProblems.Lock()
	defer storedClusterProblems.Unlock()
	out := make(map[string]string, len(storedClusterProblems.m))
	for k, v := range storedClusterProblems.m {
		out[k] = v
	}
	return out
}
