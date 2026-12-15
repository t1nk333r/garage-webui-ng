package utils

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"regexp"
	"strings"
	"sync"

	"github.com/d7eeem/garage-webui-ng/schema"
	"github.com/pelletier/go-toml/v2"
)

// DefaultClusterID is the primary cluster's ID. A request without a cluster
// prefix goes to it, and so does /api/c/default/....
const DefaultClusterID = "default"

// clusterIDPattern keeps IDs safe to put in a URL path unescaped, which is
// what lets the cluster middleware strip the prefix from Path and RawPath
// alike.
var clusterIDPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,31}$`)

// ValidClusterID reports whether id may name a cluster.
func ValidClusterID(id string) bool {
	return clusterIDPattern.MatchString(id)
}

// Where a cluster's settings come from.
const (
	SourcePrimary  = "primary"  // garage.toml and the environment
	SourceFile     = "file"     // CLUSTERS_FILE
	SourceSettings = "settings" // added in Settings, kept in the user database
)

var clusterRegistry struct {
	sync.RWMutex
	file   []*Cluster
	stored []*Cluster
}

// Clusters returns every cluster this UI manages: the primary, then the ones
// from CLUSTERS_FILE, then the ones added in Settings.
func Clusters() []*Cluster {
	clusterRegistry.RLock()
	defer clusterRegistry.RUnlock()
	out := make([]*Cluster, 0, 1+len(clusterRegistry.file)+len(clusterRegistry.stored))
	out = append(out, Garage)
	out = append(out, clusterRegistry.file...)
	return append(out, clusterRegistry.stored...)
}

// ClusterByID returns the cluster called id, or nil when there is none.
func ClusterByID(id string) *Cluster {
	for _, c := range Clusters() {
		if c.ID == id {
			return c
		}
	}
	return nil
}

// SetExtraClusters replaces the clusters from CLUSTERS_FILE. main calls it
// once at startup; tests call it to install fixtures.
func SetExtraClusters(extra []*Cluster) {
	clusterRegistry.Lock()
	defer clusterRegistry.Unlock()
	clusterRegistry.file = extra
}

// SetStoredClusters replaces the clusters added in Settings. It runs at
// startup and after every change there, so a change needs no restart. A
// request already holding the old *Cluster finishes against it.
func SetStoredClusters(stored []*Cluster) {
	clusterRegistry.Lock()
	defer clusterRegistry.Unlock()
	clusterRegistry.stored = stored
}

type clusterCtxKey struct{}

// WithCluster returns a copy of ctx that routes Garage calls to c.
func WithCluster(ctx context.Context, c *Cluster) context.Context {
	return context.WithValue(ctx, clusterCtxKey{}, c)
}

// ClusterFrom returns the cluster a request was addressed to, or the primary
// when it named none.
func ClusterFrom(ctx context.Context) *Cluster {
	if c, ok := ctx.Value(clusterCtxKey{}).(*Cluster); ok && c != nil {
		return c
	}
	return Garage
}

// ClusterSpec is everything that defines a cluster besides the primary, with
// its admin token in the clear. CLUSTERS_FILE entries and clusters added in
// Settings both end up as one, and BuildCluster turns it into a Cluster.
type ClusterSpec struct {
	ID            string
	Name          string
	AdminURL      string
	AdminToken    string
	MetricsToken  string
	S3URL         string
	S3Region      string
	S3PublicURL   string
	S3RootDomain  string
	WebRootDomain string
	WebIndex      string
	WebPublicURL  string
}

// BuildCluster checks spec and returns the cluster it describes. where
// prefixes every error ("clusters.toml: cluster \"x\""), which names a field
// and never quotes a token.
func BuildCluster(spec ClusterSpec, source, where string) (*Cluster, error) {
	if !ValidClusterID(spec.ID) {
		return nil, fmt.Errorf("%s: id must be 1 to 32 lower-case letters, digits or dashes, starting with a letter or digit", where)
	}
	if spec.ID == DefaultClusterID {
		return nil, fmt.Errorf("%s: id %q is the primary cluster's", where, DefaultClusterID)
	}
	adminURL, err := clusterURL(where, "admin_url", spec.AdminURL, true)
	if err != nil {
		return nil, err
	}
	s3URL, err := clusterURL(where, "s3_url", spec.S3URL, true)
	if err != nil {
		return nil, err
	}
	s3PublicURL, err := clusterURL(where, "s3_public_url", spec.S3PublicURL, false)
	if err != nil {
		return nil, err
	}
	adminToken := strings.TrimSpace(spec.AdminToken)
	if adminToken == "" {
		return nil, fmt.Errorf("%s: an admin token is required", where)
	}

	name := strings.TrimSpace(spec.Name)
	if name == "" {
		name = spec.ID
	}
	region := strings.TrimSpace(spec.S3Region)
	if region == "" {
		region = "garage"
	}

	return &Cluster{
		ID:     spec.ID,
		Name:   name,
		Source: source,
		Config: schema.Config{
			S3API: schema.S3API{RootDomain: spec.S3RootDomain, S3Region: region},
			S3Web: schema.S3Web{RootDomain: spec.WebRootDomain, Index: spec.WebIndex},
		},
		fixed: &clusterSettings{
			adminURL:     adminURL,
			adminToken:   adminToken,
			metricsToken: strings.TrimSpace(spec.MetricsToken),
			s3URL:        s3URL,
			s3Region:     region,
			s3PublicURL:  s3PublicURL,
			webPublicURL: strings.TrimRight(strings.TrimSpace(spec.WebPublicURL), "/"),
		},
	}, nil
}

// Spec returns the settings a cluster from CLUSTERS_FILE or Settings was
// built from, token included. Nil for the primary. Only the Settings handlers
// use it, to keep an unchanged token on an edit.
func (g *Cluster) Spec() *ClusterSpec {
	if g.fixed == nil {
		return nil
	}
	return &ClusterSpec{
		ID:            g.ID,
		Name:          g.Name,
		AdminURL:      g.fixed.adminURL,
		AdminToken:    g.fixed.adminToken,
		MetricsToken:  g.fixed.metricsToken,
		S3URL:         g.fixed.s3URL,
		S3Region:      g.fixed.s3Region,
		S3PublicURL:   g.fixed.s3PublicURL,
		S3RootDomain:  g.Config.S3API.RootDomain,
		WebRootDomain: g.Config.S3Web.RootDomain,
		WebIndex:      g.Config.S3Web.Index,
		WebPublicURL:  g.fixed.webPublicURL,
	}
}

// clusterFileEntry is one [[cluster]] table of CLUSTERS_FILE.
type clusterFileEntry struct {
	ID               string `toml:"id"`
	Name             string `toml:"name"`
	AdminURL         string `toml:"admin_url"`
	AdminToken       string `toml:"admin_token"`
	AdminTokenFile   string `toml:"admin_token_file"`
	MetricsToken     string `toml:"metrics_token"`
	MetricsTokenFile string `toml:"metrics_token_file"`
	S3URL            string `toml:"s3_url"`
	S3Region         string `toml:"s3_region"`
	S3PublicURL      string `toml:"s3_public_url"`
	S3RootDomain     string `toml:"s3_root_domain"`
	WebRootDomain    string `toml:"web_root_domain"`
	WebIndex         string `toml:"web_index"`
	WebPublicURL     string `toml:"web_public_url"`
}

type clusterFile struct {
	Cluster []clusterFileEntry `toml:"cluster"`
}

// PrimaryClusterName is what the switcher calls the primary cluster:
// CLUSTER_NAME, or "Garage" when it is unset.
func PrimaryClusterName() string {
	return GetEnv("CLUSTER_NAME", "Garage")
}

// LoadClusters reads the extra clusters from the TOML file at path. Every
// problem is an error, never a skipped entry: a cluster the operator listed
// but the UI silently dropped would look like an outage of that cluster.
// Errors name the entry and the field, never a token's value.
func LoadClusters(path string) ([]*Cluster, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("cannot read CLUSTERS_FILE: %w", err)
	}
	var file clusterFile
	if err := toml.Unmarshal(data, &file); err != nil {
		return nil, fmt.Errorf("cannot parse %s: %w", path, err)
	}

	seen := map[string]bool{DefaultClusterID: true}
	out := make([]*Cluster, 0, len(file.Cluster))
	for i, e := range file.Cluster {
		where := fmt.Sprintf("%s: cluster %d", path, i+1)
		if e.ID != "" {
			where = fmt.Sprintf("%s: cluster %q", path, e.ID)
		}
		c, err := e.resolve(where)
		if err != nil {
			return nil, err
		}
		if seen[c.ID] {
			return nil, fmt.Errorf("%s: id %q is used twice", where, c.ID)
		}
		seen[c.ID] = true
		out = append(out, c)
	}
	return out, nil
}

func (e clusterFileEntry) resolve(where string) (*Cluster, error) {
	adminToken, err := clusterSecret(where, "admin_token", e.AdminToken, e.AdminTokenFile)
	if err != nil {
		return nil, err
	}
	if adminToken == "" {
		return nil, fmt.Errorf("%s: set admin_token or admin_token_file", where)
	}
	metricsToken, err := clusterSecret(where, "metrics_token", e.MetricsToken, e.MetricsTokenFile)
	if err != nil {
		return nil, err
	}
	return BuildCluster(ClusterSpec{
		ID:            e.ID,
		Name:          e.Name,
		AdminURL:      e.AdminURL,
		AdminToken:    adminToken,
		MetricsToken:  metricsToken,
		S3URL:         e.S3URL,
		S3Region:      e.S3Region,
		S3PublicURL:   e.S3PublicURL,
		S3RootDomain:  e.S3RootDomain,
		WebRootDomain: e.WebRootDomain,
		WebIndex:      e.WebIndex,
		WebPublicURL:  e.WebPublicURL,
	}, SourceFile, where)
}

// clusterURL checks an http(s) base URL and drops trailing slashes, for the
// same reason GetAdminEndpoint does.
func clusterURL(where, field, raw string, required bool) (string, error) {
	raw = strings.TrimRight(strings.TrimSpace(raw), "/")
	if raw == "" {
		if required {
			return "", fmt.Errorf("%s: %s is required", where, field)
		}
		return "", nil
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", fmt.Errorf("%s: %s must be an http:// or https:// URL", where, field)
	}
	return raw, nil
}

// clusterSecret takes a token inline or from a file, the file winning, the
// same rule GetSecretEnv applies to the environment.
func clusterSecret(where, field, inline, file string) (string, error) {
	if file == "" {
		return strings.TrimSpace(inline), nil
	}
	data, err := os.ReadFile(file)
	if err != nil {
		return "", fmt.Errorf("%s: cannot read %s_file: %w", where, field, err)
	}
	return strings.TrimRight(string(data), "\r\n"), nil
}

// DisplayName is the name the cluster switcher shows.
func (g *Cluster) DisplayName() string {
	if g.fixed == nil {
		return PrimaryClusterName()
	}
	return g.Name
}
