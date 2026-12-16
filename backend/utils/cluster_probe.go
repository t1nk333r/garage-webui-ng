package utils

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"
)

// Outcomes of a ProbeCluster check.
const (
	ProbeOK           = "ok"
	ProbeUnreachable  = "unreachable"   // no HTTP answer: wrong address, port closed, timeout
	ProbeTokenRefused = "token_refused" // the admin API answered 401 or 403
	ProbeError        = "error"         // some other HTTP status
)

// ProbeResult is what the Settings form and -check-clusters show for a
// cluster. It carries statuses and a few facts, never a response body: an
// administrator can point the probe at any URL, and echoing bodies would turn
// it into a way to read internal pages through this server.
type ProbeResult struct {
	Admin          string `json:"admin"`
	AdminStatus    int    `json:"adminStatus,omitempty"`
	S3             string `json:"s3"`
	GarageVersion  string `json:"garageVersion,omitempty"`
	Health         string `json:"health,omitempty"`
	ConnectedNodes int    `json:"connectedNodes,omitempty"`
	KnownNodes     int    `json:"knownNodes,omitempty"`
}

// OK reports whether both APIs answered and the admin API took the token.
func (p ProbeResult) OK() bool {
	return p.Admin == ProbeOK && p.S3 == ProbeOK
}

// probeTimeout bounds each request of a probe.
const probeTimeout = 5 * time.Second

var probeClient = &http.Client{
	Timeout:   probeTimeout,
	Transport: Outbound,
	// A redirect is reported as the status it is, never followed.
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

// ProbeCluster checks a cluster's admin API with its token and whether its S3
// API answers at all. Bodies are read only from the admin API, only after it
// accepted the token, and only to pick out the health and version.
func ProbeCluster(ctx context.Context, adminURL, adminToken, s3URL string) ProbeResult {
	var res ProbeResult

	health, status, err := probeGet(ctx, adminURL+"/v2/GetClusterHealth", adminToken)
	switch {
	case err != nil:
		res.Admin = ProbeUnreachable
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		res.Admin, res.AdminStatus = ProbeTokenRefused, status
	case status != http.StatusOK:
		res.Admin, res.AdminStatus = ProbeError, status
	default:
		res.Admin = ProbeOK
		var h struct {
			Status         string `json:"status"`
			KnownNodes     int    `json:"knownNodes"`
			ConnectedNodes int    `json:"connectedNodes"`
		}
		if json.Unmarshal(health, &h) == nil {
			res.Health, res.KnownNodes, res.ConnectedNodes = h.Status, h.KnownNodes, h.ConnectedNodes
		}
		if info, status, err := probeGet(ctx, adminURL+"/v2/GetNodeInfo?node=self", adminToken); err == nil && status == http.StatusOK {
			var ni struct {
				Success map[string]struct {
					GarageVersion string `json:"garageVersion"`
				} `json:"success"`
			}
			if json.Unmarshal(info, &ni) == nil {
				for _, n := range ni.Success {
					res.GarageVersion = n.GarageVersion
				}
			}
		}
	}

	// Any HTTP answer means the S3 API is there; anonymous requests get 403.
	if _, _, err := probeGet(ctx, s3URL+"/", ""); err != nil {
		res.S3 = ProbeUnreachable
	} else {
		res.S3 = ProbeOK
	}
	return res
}

// probeGet returns the body of a 200 (at most 64 KiB) and the status.
func probeGet(ctx context.Context, url, token string) ([]byte, int, error) {
	ctx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, 0, err
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := probeClient.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
		return nil, resp.StatusCode, nil
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if err != nil {
		return nil, 0, errors.New("cannot read the answer")
	}
	return body, resp.StatusCode, nil
}
