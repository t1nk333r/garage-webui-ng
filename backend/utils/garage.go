package utils

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/d7eeem/garage-webui-ng/schema"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/pelletier/go-toml/v2"
)

// Cluster is one Garage cluster this UI manages. The primary cluster is
// Garage: it reads garage.toml (CONFIG_PATH) and the environment at call time,
// exactly as a single-cluster install always has. Further clusters come from
// CLUSTERS_FILE (clusters.go) and carry fixed settings; they never consult the
// environment, so API_ADMIN_KEY and friends can only ever reach the primary.
type Cluster struct {
	// ID addresses the cluster in API paths (/api/c/<id>/...). Name is what
	// the cluster switcher shows.
	ID   string
	Name string
	// Source says where the settings come from: SourcePrimary, SourceFile or
	// SourceSettings.
	Source string

	// Config is the primary's parsed garage.toml. For a cluster from
	// CLUSTERS_FILE it is filled from that file's entry, so the browser-safe
	// projection in GET /config works the same way for every cluster.
	Config schema.Config

	// fixed is nil for the primary and set for every cluster from
	// CLUSTERS_FILE.
	fixed *clusterSettings
}

// clusterSettings are the resolved settings of a cluster from CLUSTERS_FILE.
type clusterSettings struct {
	adminURL     string
	adminToken   string
	metricsToken string
	s3URL        string
	s3Region     string
	s3PublicURL  string
	webPublicURL string
}

// Garage is the primary cluster.
var Garage = &Cluster{ID: DefaultClusterID, Source: SourcePrimary}

// adminHTTPClient is shared across all admin API calls so connections are
// reused. The timeout bounds a Garage node that accepts connections but never
// responds; without it a stalled node pins a handler goroutine forever.
var adminHTTPClient = &http.Client{
	Timeout:   30 * time.Second,
	Transport: Outbound,
}

func (g *Cluster) LoadConfig() error {
	path := GetEnv("CONFIG_PATH", "/etc/garage.toml")
	data, err := os.ReadFile(path)

	if err != nil {
		return err
	}

	var cfg schema.Config
	err = toml.Unmarshal(data, &cfg)
	if err != nil {
		return fmt.Errorf("cannot parse %s: %w", path, err)
	}

	g.Config = cfg

	return nil
}

func (g *Cluster) GetAdminEndpoint() string {
	if g.fixed != nil {
		return g.fixed.adminURL
	}
	// TrimRight: callers concatenate a leading-slash path onto this
	// (Fetch does fmt.Sprintf("%s%s", ...)), so an operator's trailing
	// slash would silently produce "//v2/ListBuckets" and break every
	// admin call. Upstream khairul169/garage-webui#54.
	endpoint := strings.TrimRight(os.Getenv("API_BASE_URL"), "/")
	if len(endpoint) > 0 {
		return endpoint
	}

	host := strings.Split(g.Config.RPCPublicAddr, ":")[0]
	port := LastString(strings.Split(g.Config.Admin.APIBindAddr, ":"))

	endpoint = fmt.Sprintf("%s:%s", host, port)
	if !strings.HasPrefix(endpoint, "http") {
		endpoint = fmt.Sprintf("http://%s", endpoint)
	}

	return endpoint
}

func (g *Cluster) GetS3Endpoint() string {
	if g.fixed != nil {
		return g.fixed.s3URL
	}
	// TrimRight for the same reason as GetAdminEndpoint.
	endpoint := strings.TrimRight(os.Getenv("S3_ENDPOINT_URL"), "/")
	if len(endpoint) > 0 {
		return endpoint
	}

	host := strings.Split(g.Config.RPCPublicAddr, ":")[0]
	port := LastString(strings.Split(g.Config.S3API.APIBindAddr, ":"))

	endpoint = fmt.Sprintf("%s:%s", host, port)
	if !strings.HasPrefix(endpoint, "http") {
		endpoint = fmt.Sprintf("http://%s", endpoint)
	}

	return endpoint
}

// GetS3PublicEndpoint returns the endpoint used to SIGN share links — it must be
// reachable by link recipients. Falls back to the internal S3 endpoint.
func (g *Cluster) GetS3PublicEndpoint() string {
	if g.fixed != nil {
		if g.fixed.s3PublicURL != "" {
			return g.fixed.s3PublicURL
		}
		return g.fixed.s3URL
	}
	if ep := strings.TrimRight(os.Getenv("S3_PUBLIC_ENDPOINT_URL"), "/"); ep != "" {
		return ep
	}
	return g.GetS3Endpoint()
}

// IsSharingEnabled reports whether a public S3 endpoint is explicitly configured.
// Presigned share links are only offered when it is (an internal-only endpoint
// produces links unreachable to external recipients).
func (g *Cluster) IsSharingEnabled() bool {
	if g.fixed != nil {
		return g.fixed.s3PublicURL != ""
	}
	// Trimmed the same way GetS3PublicEndpoint reads it, so the two cannot
	// disagree: a value of "/" must not report sharing as configured while
	// the endpoint silently falls back to the internal one.
	return strings.TrimRight(os.Getenv("S3_PUBLIC_ENDPOINT_URL"), "/") != ""
}

// GetWebPublicURL returns the operator-declared public base URL for static
// website hosting, or "" when unset.
//
// The app cannot derive this: garage.toml describes Garage's own web listener
// (plain HTTP on bind_addr's port), not whatever reverse proxy fronts it. A
// deployment serving this UI over HTTPS almost certainly serves its buckets
// over HTTPS too, and an http:// link from an https:// page is mixed content.
//
// Contains "{bucket}" ⇒ vhost style, the token is substituted. Otherwise ⇒
// path style, the bucket name becomes the first path segment. The frontend
// (src/lib/website.ts) performs the substitution; this only transports the
// value.
func (g *Cluster) GetWebPublicURL() string {
	if g.fixed != nil {
		return g.fixed.webPublicURL
	}
	return strings.TrimRight(os.Getenv("S3_WEB_PUBLIC_URL"), "/")
}

func (g *Cluster) GetS3Region() string {
	if g.fixed != nil {
		return g.fixed.s3Region
	}
	endpoint := os.Getenv("S3_REGION")
	if len(endpoint) > 0 {
		return endpoint
	}
	if len(g.Config.S3API.S3Region) == 0 {
		return "garage"
	}
	return g.Config.S3API.S3Region
}

func (g *Cluster) GetAdminKey() string {
	if g.fixed != nil {
		return g.fixed.adminToken
	}
	key := GetSecretEnv("API_ADMIN_KEY")
	if len(key) > 0 {
		return key
	}
	return g.Config.Admin.AdminToken
}

type FetchOptions struct {
	Method  string
	Params  map[string]string
	Body    interface{}
	Headers map[string]string
}

func (g *Cluster) Fetch(url string, options *FetchOptions) ([]byte, error) {
	var reqBody io.Reader
	reqUrl := fmt.Sprintf("%s%s", g.GetAdminEndpoint(), url)
	method := http.MethodGet

	if len(options.Method) > 0 {
		method = options.Method
	}

	if options.Body != nil {
		body, err := json.Marshal(options.Body)
		if err != nil {
			return nil, err
		}
		reqBody = bytes.NewBuffer(body)
	}

	req, err := http.NewRequest(method, reqUrl, reqBody)
	if err != nil {
		return nil, err
	}

	if options.Params != nil {
		q := req.URL.Query()
		for k, v := range options.Params {
			q.Add(k, v)
		}
		req.URL.RawQuery = q.Encode()
	}

	// Add auth token
	req.Header.Add("Authorization", fmt.Sprintf("Bearer %s", g.GetAdminKey()))

	if options.Headers != nil {
		for k, v := range options.Headers {
			req.Header.Add(k, v)
		}
	}

	res, err := adminHTTPClient.Do(req)
	if err != nil {
		return nil, err
	}
	if res.Body != nil {
		defer res.Body.Close()
	}

	if res.StatusCode != 200 {
		body, err := io.ReadAll(res.Body)
		if err != nil {
			return nil, fmt.Errorf("unexpected status code: %d (cannot read body: %w)", res.StatusCode, err)
		}

		message := fmt.Sprintf("unexpected status code: %d", res.StatusCode)

		var data map[string]interface{}
		if err := json.Unmarshal(body, &data); err == nil && data["message"] != nil {
			message = fmt.Sprintf("%v", data["message"])
		}

		return nil, errors.New(message)
	}

	body, err := io.ReadAll(res.Body)
	if err != nil {
		return nil, err
	}

	return body, nil
}

func (g *Cluster) metricsToken() string {
	if g.fixed != nil {
		return g.fixed.metricsToken
	}
	return g.Config.Admin.MetricsToken
}

// FetchMetrics fetches Garage's Prometheus /metrics endpoint using the
// metrics_token (distinct from the admin token). Returns the raw text body.
func (g *Cluster) FetchMetrics() ([]byte, error) {
	req, err := http.NewRequest(http.MethodGet, g.GetAdminEndpoint()+"/metrics", nil)
	if err != nil {
		return nil, err
	}
	if t := g.metricsToken(); t != "" {
		req.Header.Set("Authorization", "Bearer "+t)
	}
	res, err := adminHTTPClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return nil, fmt.Errorf("metrics endpoint returned status %d (is metrics_token set?)", res.StatusCode)
	}
	return io.ReadAll(res.Body)
}
