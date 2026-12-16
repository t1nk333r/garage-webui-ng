package router

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/d7eeem/garage-webui-ng/utils"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
	"github.com/aws/smithy-go"
)

// Bucket CORS rules.
//
// These rules answer the preflight requests of web pages on other sites that
// talk to the bucket's S3 API (presigned uploads, fetches) or its website
// endpoint. They have nothing to do with this console: its browser only ever
// calls this server, same origin, and this server talks to Garage. So nothing
// here adds a CORS header to a console response.
//
// All three CORS endpoints are owner-only on Garage, so everything here signs
// with an owner key (getS3OwnerClient), the same as lifecycle.go. The frontend
// reads and writes corsRule, a flat shape this file turns into the SDK's types
// and back.

const (
	corsMaxRules     = 100 // S3's limit
	corsMaxIDLen     = 255
	corsMaxAgeLimit  = 86400
	corsRequestBytes = 1 << 20
)

// corsMethods are the methods this UI offers. Garage also accepts "*", but the
// five boxes cover every method a browser sends to S3.
var corsMethods = map[string]bool{"GET": true, "PUT": true, "POST": true, "DELETE": true, "HEAD": true}

// corsRule is one rule as the web UI sees it.
type corsRule struct {
	ID             string   `json:"id"`
	AllowedOrigins []string `json:"allowedOrigins"`
	AllowedMethods []string `json:"allowedMethods"`
	AllowedHeaders []string `json:"allowedHeaders"`
	ExposeHeaders  []string `json:"exposeHeaders"`
	MaxAgeSeconds  *int32   `json:"maxAgeSeconds"`
}

type corsStatus struct {
	Available bool       `json:"available"`
	Reason    string     `json:"reason"`
	Rules     []corsRule `json:"rules"`
}

type corsRequest struct {
	Rules []corsRule `json:"rules"`
}

type corsResponse struct {
	Rules []corsRule `json:"rules"`
}

// Cors serves /cors/{bucket}.
type Cors struct{}

// Get reads the bucket's rules. It answers 200 with available=false and a
// reason when the bucket has no key that may read them.
func (c *Cors) Get(w http.ResponseWriter, r *http.Request) {
	bucket := r.PathValue("bucket")
	client, s3Bucket, err := getS3OwnerClient(utils.ClusterFrom(r.Context()), bucket)
	if err != nil {
		var noKey *noUsableKeyError
		if errors.As(err, &noKey) {
			utils.ResponseSuccess(w, corsStatus{Reason: noKey.Error(), Rules: []corsRule{}})
			return
		}
		utils.ResponseError(w, err)
		return
	}

	rules, err := readCors(r.Context(), client, s3Bucket)
	if err != nil {
		utils.ResponseError(w, fmt.Errorf("cannot read CORS rules: %w", err))
		return
	}
	utils.ResponseSuccess(w, corsStatus{Available: true, Rules: rules})
}

// Put replaces the bucket's whole CORS configuration, as S3 does. An empty list
// removes it. It answers with the rules read back from Garage.
func (c *Cors) Put(w http.ResponseWriter, r *http.Request) {
	bucket := r.PathValue("bucket")

	var req corsRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, corsRequestBytes)).Decode(&req); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			utils.ResponseErrorStatus(w, errors.New("request body is too large"), http.StatusBadRequest)
			return
		}
		utils.ResponseErrorStatus(w, errors.New("invalid request body"), http.StatusBadRequest)
		return
	}
	rules, err := validateCorsRules(req.Rules)
	if err != nil {
		utils.ResponseErrorStatus(w, err, http.StatusBadRequest)
		return
	}

	client, s3Bucket, err := getS3OwnerClient(utils.ClusterFrom(r.Context()), bucket)
	if err != nil {
		var noKey *noUsableKeyError
		if errors.As(err, &noKey) {
			utils.ResponseErrorStatus(w, noKey, http.StatusConflict)
			return
		}
		utils.ResponseError(w, err)
		return
	}

	if len(rules) == 0 {
		_, err = client.DeleteBucketCors(r.Context(), &s3.DeleteBucketCorsInput{Bucket: &s3Bucket})
	} else {
		_, err = client.PutBucketCors(r.Context(), &s3.PutBucketCorsInput{
			Bucket:            &s3Bucket,
			CORSConfiguration: &types.CORSConfiguration{CORSRules: corsToS3(rules)},
		})
	}
	if err != nil {
		if rejected(err) {
			utils.ResponseErrorStatus(w, fmt.Errorf("Garage refused the rules: %s", apiMessage(err)), http.StatusBadRequest)
			return
		}
		utils.ResponseError(w, fmt.Errorf("cannot save CORS rules: %w", err))
		return
	}

	stored, err := readCors(r.Context(), client, s3Bucket)
	if err != nil {
		utils.ResponseError(w, fmt.Errorf("saved, but cannot read the rules back: %w", err))
		return
	}
	utils.ResponseSuccess(w, corsResponse{Rules: stored})
}

// readCors returns the bucket's rules; a bucket with none has an empty list,
// not an error.
func readCors(ctx context.Context, client *s3.Client, s3Bucket string) ([]corsRule, error) {
	out, err := client.GetBucketCors(ctx, &s3.GetBucketCorsInput{Bucket: &s3Bucket})
	if err != nil {
		var apiErr smithy.APIError
		if errors.As(err, &apiErr) && apiErr.ErrorCode() == "NoSuchCORSConfiguration" {
			return []corsRule{}, nil
		}
		return nil, err
	}
	rules := make([]corsRule, 0, len(out.CORSRules))
	for _, r := range out.CORSRules {
		rules = append(rules, corsFromS3(r))
	}
	return rules, nil
}

// validateCorsRules checks rules the way Garage will, with messages a person
// can act on, and returns them with empty IDs filled in and methods in upper
// case. Nothing it rejects is ever sent to Garage.
func validateCorsRules(in []corsRule) ([]corsRule, error) {
	if len(in) > corsMaxRules {
		return nil, fmt.Errorf("a bucket can have at most %d CORS rules", corsMaxRules)
	}
	rules := make([]corsRule, len(in))
	copy(rules, in)

	used := make(map[string]bool, len(rules))
	for _, r := range rules {
		if r.ID == "" {
			continue
		}
		if len(r.ID) > corsMaxIDLen {
			return nil, fmt.Errorf("a rule name can be at most %d characters", corsMaxIDLen)
		}
		if used[r.ID] {
			return nil, fmt.Errorf("two rules are named %q; names must be unique", r.ID)
		}
		used[r.ID] = true
	}
	next := 1
	for i := range rules {
		if rules[i].ID != "" {
			continue
		}
		for used[fmt.Sprintf("rule-%d", next)] {
			next++
		}
		rules[i].ID = fmt.Sprintf("rule-%d", next)
		used[rules[i].ID] = true
	}

	for i := range rules {
		if err := validateCorsRule(&rules[i]); err != nil {
			return nil, fmt.Errorf("rule %q: %w", rules[i].ID, err)
		}
	}
	return rules, nil
}

// validateCorsRule checks one rule and upper-cases its methods in place.
func validateCorsRule(r *corsRule) error {
	if len(r.AllowedOrigins) == 0 {
		return errors.New("add at least one origin")
	}
	if len(r.AllowedMethods) == 0 {
		return errors.New("choose at least one method")
	}

	methods := make([]string, len(r.AllowedMethods))
	for i, m := range r.AllowedMethods {
		up := strings.ToUpper(strings.TrimSpace(m))
		if !corsMethods[up] {
			return fmt.Errorf("%q is not a method this page can set; use GET, PUT, POST, DELETE or HEAD", m)
		}
		methods[i] = up
	}
	r.AllowedMethods = methods

	for _, o := range r.AllowedOrigins {
		if err := validateCorsOrigin(o); err != nil {
			return err
		}
	}
	for _, h := range r.AllowedHeaders {
		if !isHeaderName(h) {
			return fmt.Errorf("%q is not a valid header name", h)
		}
	}
	for _, h := range r.ExposeHeaders {
		if !isHeaderName(h) {
			return fmt.Errorf("%q is not a valid header name", h)
		}
	}
	if m := r.MaxAgeSeconds; m != nil && (*m < 0 || *m > corsMaxAgeLimit) {
		return fmt.Errorf("max age must be between 0 and %d seconds", corsMaxAgeLimit)
	}
	return nil
}

// validateCorsOrigin accepts "*", or scheme://host[:port] with at most one "*"
// and nothing after the host.
func validateCorsOrigin(o string) error {
	if o == "*" {
		return nil
	}
	bad := fmt.Errorf("%q is not a valid origin; use * or something like https://app.example.com", o)
	if strings.ContainsAny(o, " \t\r\n") || strings.Count(o, "*") > 1 {
		return bad
	}
	scheme, host, ok := strings.Cut(o, "://")
	if !ok || scheme == "" || host == "" {
		return bad
	}
	for i, c := range scheme {
		letter := c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
		if !letter && (i == 0 || !(c >= '0' && c <= '9' || c == '+' || c == '-' || c == '.')) {
			return bad
		}
	}
	if strings.ContainsAny(host, "/?#@\\") {
		return bad
	}
	return nil
}

// isHeaderName reports whether s is an HTTP token (RFC 9110), which includes
// the "*" wildcard Garage accepts.
func isHeaderName(s string) bool {
	if s == "" {
		return false
	}
	for _, c := range s {
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9':
		case strings.ContainsRune("!#$%&'*+-.^_`|~", c):
		default:
			return false
		}
	}
	return true
}

// corsToS3 turns validated rules into the SDK's types.
func corsToS3(rules []corsRule) []types.CORSRule {
	out := make([]types.CORSRule, 0, len(rules))
	for _, r := range rules {
		out = append(out, types.CORSRule{
			ID:             aws.String(r.ID),
			AllowedOrigins: r.AllowedOrigins,
			AllowedMethods: r.AllowedMethods,
			AllowedHeaders: r.AllowedHeaders,
			ExposeHeaders:  r.ExposeHeaders,
			MaxAgeSeconds:  r.MaxAgeSeconds,
		})
	}
	return out
}

// corsFromS3 flattens a stored rule into the web UI's shape. Lists are never
// nil, so the JSON always has [] and not null.
func corsFromS3(r types.CORSRule) corsRule {
	orEmpty := func(s []string) []string {
		if s == nil {
			return []string{}
		}
		return s
	}
	return corsRule{
		ID:             aws.ToString(r.ID),
		AllowedOrigins: orEmpty(r.AllowedOrigins),
		AllowedMethods: orEmpty(r.AllowedMethods),
		AllowedHeaders: orEmpty(r.AllowedHeaders),
		ExposeHeaders:  orEmpty(r.ExposeHeaders),
		MaxAgeSeconds:  r.MaxAgeSeconds,
	}
}
