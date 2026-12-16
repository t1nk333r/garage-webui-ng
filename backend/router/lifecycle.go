package router

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/d7eeem/garage-webui-ng/utils"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
	"github.com/aws/smithy-go"
)

// Bucket lifecycle rules.
//
// Garage implements two lifecycle actions: Expiration (after N days or on a
// date) and AbortIncompleteMultipartUpload. All three lifecycle endpoints are
// owner-only on Garage, so everything here signs with an owner key
// (getS3OwnerClient), never the read-write key the Browse tab uses.
//
// The frontend never sees S3 XML. It reads and writes lifecycleRule, a flat
// shape that maps one to one onto what Garage can store, and this file turns
// it into the SDK's types and back. Garage's filter rule is strict: no
// condition is a Prefix of "", one condition goes in the filter directly, and
// two or more must be wrapped in And (a lone condition must not be).

const (
	lifecycleMaxRules     = 1000
	lifecycleMaxIDLen     = 255
	lifecycleMaxDays      = 36500
	lifecycleRequestBytes = 1 << 20

	// Garage reads a date as midnight UTC only.
	lifecycleDateLayout = "2006-01-02"
)

// lifecycleRule is one rule as the web UI sees it.
type lifecycleRule struct {
	ID      string `json:"id"`
	Enabled bool   `json:"enabled"`

	// The filter. An empty prefix with no sizes means the whole bucket.
	Prefix          string `json:"prefix"`
	SizeGreaterThan *int64 `json:"sizeGreaterThan"`
	SizeLessThan    *int64 `json:"sizeLessThan"`

	// The actions. At least one is set; the two expirations are exclusive.
	ExpirationDays        *int32  `json:"expirationDays"`
	ExpirationDate        *string `json:"expirationDate"` // YYYY-MM-DD
	AbortUploadsAfterDays *int32  `json:"abortUploadsAfterDays"`
}

type lifecycleStatus struct {
	Available bool            `json:"available"`
	Reason    string          `json:"reason"`
	Rules     []lifecycleRule `json:"rules"`
}

type lifecycleRequest struct {
	Rules []lifecycleRule `json:"rules"`
}

type lifecycleResponse struct {
	Rules []lifecycleRule `json:"rules"`
}

// Lifecycle serves /lifecycle/{bucket}.
type Lifecycle struct{}

// Get reads the bucket's rules. It answers 200 with available=false and a
// reason when the bucket has no key that may read them, so the page can say
// what to do instead of failing.
func (l *Lifecycle) Get(w http.ResponseWriter, r *http.Request) {
	bucket := r.PathValue("bucket")
	client, s3Bucket, err := getS3OwnerClient(utils.ClusterFrom(r.Context()), bucket)
	if err != nil {
		var noKey *noUsableKeyError
		if errors.As(err, &noKey) {
			utils.ResponseSuccess(w, lifecycleStatus{Reason: noKey.Error(), Rules: []lifecycleRule{}})
			return
		}
		utils.ResponseError(w, err)
		return
	}

	rules, err := readLifecycle(r.Context(), client, s3Bucket)
	if err != nil {
		utils.ResponseError(w, fmt.Errorf("cannot read lifecycle rules: %w", err))
		return
	}
	utils.ResponseSuccess(w, lifecycleStatus{Available: true, Rules: rules})
}

// Put replaces the bucket's whole lifecycle configuration, as S3 does. An empty
// list removes it. It answers with the rules read back from Garage, so the page
// shows what was stored.
func (l *Lifecycle) Put(w http.ResponseWriter, r *http.Request) {
	bucket := r.PathValue("bucket")

	var req lifecycleRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, lifecycleRequestBytes)).Decode(&req); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			utils.ResponseErrorStatus(w, errors.New("request body is too large"), http.StatusBadRequest)
			return
		}
		utils.ResponseErrorStatus(w, errors.New("invalid request body"), http.StatusBadRequest)
		return
	}
	rules, err := validateLifecycleRules(req.Rules)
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
		_, err = client.DeleteBucketLifecycle(r.Context(), &s3.DeleteBucketLifecycleInput{Bucket: &s3Bucket})
	} else {
		var sdkRules []types.LifecycleRule
		sdkRules, err = lifecycleToS3(rules)
		if err != nil {
			utils.ResponseErrorStatus(w, err, http.StatusBadRequest)
			return
		}
		_, err = client.PutBucketLifecycleConfiguration(r.Context(), &s3.PutBucketLifecycleConfigurationInput{
			Bucket:                 &s3Bucket,
			LifecycleConfiguration: &types.BucketLifecycleConfiguration{Rules: sdkRules},
		})
	}
	if err != nil {
		if rejected(err) {
			utils.ResponseErrorStatus(w, fmt.Errorf("Garage refused the rules: %s", apiMessage(err)), http.StatusBadRequest)
			return
		}
		utils.ResponseError(w, fmt.Errorf("cannot save lifecycle rules: %w", err))
		return
	}

	stored, err := readLifecycle(r.Context(), client, s3Bucket)
	if err != nil {
		utils.ResponseError(w, fmt.Errorf("saved, but cannot read the rules back: %w", err))
		return
	}
	utils.ResponseSuccess(w, lifecycleResponse{Rules: stored})
}

// rejected reports whether Garage answered that the request itself is wrong, as
// opposed to a failure of the cluster or of the key.
func rejected(err error) bool {
	var apiErr smithy.APIError
	if errors.As(err, &apiErr) {
		switch apiErr.ErrorCode() {
		case "InvalidArgument", "MalformedXML", "InvalidRequest":
			return true
		}
	}
	var withStatus interface{ HTTPStatusCode() int }
	return errors.As(err, &withStatus) && withStatus.HTTPStatusCode() == http.StatusBadRequest
}

// apiMessage is Garage's own message for err, or the whole error without one.
func apiMessage(err error) string {
	var apiErr smithy.APIError
	if errors.As(err, &apiErr) && apiErr.ErrorMessage() != "" {
		return apiErr.ErrorMessage()
	}
	return err.Error()
}

// readLifecycle returns the bucket's rules; a bucket with none has an empty
// list, not an error.
func readLifecycle(ctx context.Context, client *s3.Client, s3Bucket string) ([]lifecycleRule, error) {
	out, err := client.GetBucketLifecycleConfiguration(ctx, &s3.GetBucketLifecycleConfigurationInput{Bucket: &s3Bucket})
	if err != nil {
		var apiErr smithy.APIError
		if errors.As(err, &apiErr) && apiErr.ErrorCode() == "NoSuchLifecycleConfiguration" {
			return []lifecycleRule{}, nil
		}
		return nil, err
	}
	rules := make([]lifecycleRule, 0, len(out.Rules))
	for _, r := range out.Rules {
		rules = append(rules, lifecycleFromS3(r))
	}
	return rules, nil
}

// validateLifecycleRules checks rules the way Garage will, with messages a
// person can act on, and returns them with empty IDs filled in. Nothing it
// rejects is ever sent to Garage.
func validateLifecycleRules(in []lifecycleRule) ([]lifecycleRule, error) {
	if len(in) > lifecycleMaxRules {
		return nil, fmt.Errorf("a bucket can have at most %d lifecycle rules", lifecycleMaxRules)
	}
	rules := append([]lifecycleRule(nil), in...)

	used := make(map[string]bool, len(rules))
	for _, r := range rules {
		if r.ID == "" {
			continue
		}
		if len(r.ID) > lifecycleMaxIDLen {
			return nil, fmt.Errorf("a rule name can be at most %d characters", lifecycleMaxIDLen)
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

	for _, r := range rules {
		if err := validateLifecycleRule(r); err != nil {
			return nil, fmt.Errorf("rule %q: %w", r.ID, err)
		}
	}
	return rules, nil
}

func validateLifecycleRule(r lifecycleRule) error {
	if r.ExpirationDays == nil && r.ExpirationDate == nil && r.AbortUploadsAfterDays == nil {
		return errors.New("choose what the rule does: delete objects, or abort unfinished uploads")
	}
	if r.ExpirationDays != nil && r.ExpirationDate != nil {
		return errors.New("delete objects after a number of days or on a date, not both")
	}
	for _, d := range []struct {
		name string
		days *int32
	}{
		{"days until objects are deleted", r.ExpirationDays},
		{"days until unfinished uploads abort", r.AbortUploadsAfterDays},
	} {
		if d.days != nil && (*d.days < 1 || *d.days > lifecycleMaxDays) {
			return fmt.Errorf("%s must be between 1 and %d", d.name, lifecycleMaxDays)
		}
	}
	if r.ExpirationDate != nil {
		if _, err := time.Parse(lifecycleDateLayout, *r.ExpirationDate); err != nil {
			return errors.New("the deletion date must look like 2026-12-31")
		}
	}
	for _, size := range []*int64{r.SizeGreaterThan, r.SizeLessThan} {
		if size != nil && *size < 0 {
			return errors.New("object sizes cannot be negative")
		}
	}
	if r.SizeGreaterThan != nil && r.SizeLessThan != nil && *r.SizeGreaterThan >= *r.SizeLessThan {
		return errors.New("the minimum size must be smaller than the maximum size")
	}
	return nil
}

// lifecycleToS3 turns validated rules into the SDK's types.
func lifecycleToS3(rules []lifecycleRule) ([]types.LifecycleRule, error) {
	out := make([]types.LifecycleRule, 0, len(rules))
	for _, r := range rules {
		rule := types.LifecycleRule{
			ID:     aws.String(r.ID),
			Status: types.ExpirationStatusDisabled,
			Filter: lifecycleFilterToS3(r),
		}
		if r.Enabled {
			rule.Status = types.ExpirationStatusEnabled
		}
		switch {
		case r.ExpirationDays != nil:
			rule.Expiration = &types.LifecycleExpiration{Days: r.ExpirationDays}
		case r.ExpirationDate != nil:
			// Midnight UTC: Garage refuses any other time of day.
			date, err := time.Parse(lifecycleDateLayout, *r.ExpirationDate)
			if err != nil {
				return nil, fmt.Errorf("rule %q: the deletion date must look like 2026-12-31", r.ID)
			}
			rule.Expiration = &types.LifecycleExpiration{Date: aws.Time(date.UTC())}
		}
		if r.AbortUploadsAfterDays != nil {
			rule.AbortIncompleteMultipartUpload = &types.AbortIncompleteMultipartUpload{
				DaysAfterInitiation: r.AbortUploadsAfterDays,
			}
		}
		out = append(out, rule)
	}
	return out, nil
}

// lifecycleFilterToS3 builds the filter the way Garage requires: no condition
// is an empty prefix, one condition stands alone, two or more sit in And.
func lifecycleFilterToS3(r lifecycleRule) *types.LifecycleRuleFilter {
	n := 0
	if r.Prefix != "" {
		n++
	}
	if r.SizeGreaterThan != nil {
		n++
	}
	if r.SizeLessThan != nil {
		n++
	}

	var prefix *string
	if r.Prefix != "" {
		prefix = aws.String(r.Prefix)
	}
	switch {
	case n == 0:
		return &types.LifecycleRuleFilter{Prefix: aws.String("")}
	case n == 1:
		return &types.LifecycleRuleFilter{
			Prefix:                prefix,
			ObjectSizeGreaterThan: r.SizeGreaterThan,
			ObjectSizeLessThan:    r.SizeLessThan,
		}
	default:
		return &types.LifecycleRuleFilter{And: &types.LifecycleRuleAndOperator{
			Prefix:                prefix,
			ObjectSizeGreaterThan: r.SizeGreaterThan,
			ObjectSizeLessThan:    r.SizeLessThan,
		}}
	}
}

// lifecycleFromS3 flattens a stored rule into the web UI's shape.
func lifecycleFromS3(r types.LifecycleRule) lifecycleRule {
	out := lifecycleRule{
		ID:      aws.ToString(r.ID),
		Enabled: r.Status == types.ExpirationStatusEnabled,
	}

	// A rule's own Prefix is the deprecated form; Garage refuses to store it,
	// but read it anyway rather than show a rule that seems to cover the whole
	// bucket.
	out.Prefix = aws.ToString(r.Prefix)
	if f := r.Filter; f != nil {
		if f.Prefix != nil {
			out.Prefix = *f.Prefix
		}
		out.SizeGreaterThan = f.ObjectSizeGreaterThan
		out.SizeLessThan = f.ObjectSizeLessThan
		if and := f.And; and != nil {
			if and.Prefix != nil {
				out.Prefix = *and.Prefix
			}
			out.SizeGreaterThan = and.ObjectSizeGreaterThan
			out.SizeLessThan = and.ObjectSizeLessThan
		}
	}

	if e := r.Expiration; e != nil {
		out.ExpirationDays = e.Days
		if e.Date != nil {
			date := e.Date.UTC().Format(lifecycleDateLayout)
			out.ExpirationDate = &date
		}
	}
	if a := r.AbortIncompleteMultipartUpload; a != nil {
		out.AbortUploadsAfterDays = a.DaysAfterInitiation
	}
	return out
}
