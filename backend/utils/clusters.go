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

var clusterRegistry struct {
	sync.RWMutex
	extra []*Cluster
}

// Clusters returns every cluster this UI manages, the primary first.
func Clusters() []*Cluster {
	clusterRegistry.RLock()
	defer clusterRegistry.RUnlock()
	return append([]*Cluster{Garage}, clusterRegistry.extra...)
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

// SetExtraClusters replaces the clusters managed besides the primary. main
// calls it once at startup; tests call it to install fixtures.
func SetExtraClusters(extra []*Cluster) {
	clusterRegistry.Lock()
	defer clusterRegistry.Unlock()
	clusterRegistry.extra = extra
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
			return nil, fmt.Errorf("%s: id %q is used twice (%q is the primary cluster's)", where, c.ID, DefaultClusterID)
		}
		seen[c.ID] = true
		out = append(out, c)
	}
	return out, nil
}

func (e clusterFileEntry) resolve(where string) (*Cluster, error) {
	if !ValidClusterID(e.ID) {
		return nil, fmt.Errorf("%s: id must be 1 to 32 lower-case letters, digits or dashes, starting with a letter or digit", where)
	}
	adminURL, err := clusterURL(where, "admin_url", e.AdminURL, true)
	if err != nil {
		return nil, err
	}
	s3URL, err := clusterURL(where, "s3_url", e.S3URL, true)
	if err != nil {
		return nil, err
	}
	s3PublicURL, err := clusterURL(where, "s3_public_url", e.S3PublicURL, false)
	if err != nil {
		return nil, err
	}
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

	name := strings.TrimSpace(e.Name)
	if name == "" {
		name = e.ID
	}
	region := e.S3Region
	if region == "" {
		region = "garage"
	}

	return &Cluster{
		ID:   e.ID,
		Name: name,
		Config: schema.Config{
			S3API: schema.S3API{RootDomain: e.S3RootDomain, S3Region: region},
			S3Web: schema.S3Web{RootDomain: e.WebRootDomain, Index: e.WebIndex},
		},
		fixed: &clusterSettings{
			adminURL:     adminURL,
			adminToken:   adminToken,
			metricsToken: metricsToken,
			s3URL:        s3URL,
			s3Region:     region,
			s3PublicURL:  s3PublicURL,
			webPublicURL: strings.TrimRight(e.WebPublicURL, "/"),
		},
	}, nil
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
