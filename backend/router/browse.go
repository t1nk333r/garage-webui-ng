package router

import (
	"archive/zip"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/d7eeem/garage-webui-ng/schema"
	"github.com/d7eeem/garage-webui-ng/utils"
	"io"
	"log"
	"mime"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/aws/aws-sdk-go-v2/aws"
	awshttp "github.com/aws/aws-sdk-go-v2/aws/transport/http"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
	"github.com/aws/smithy-go"
	"github.com/aws/smithy-go/middleware"
)

type Browse struct{}

func (b *Browse) GetObjects(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	bucket := r.PathValue("bucket")
	prefix := query.Get("prefix")

	limit := normalizeListLimit(query.Get("limit"))

	var continuationToken *string
	if next := query.Get("next"); next != "" {
		continuationToken = aws.String(next)
	}

	client, s3Bucket, err := getS3Client(utils.ClusterFrom(r.Context()), bucket)
	if err != nil {
		utils.ResponseError(w, err)
		return
	}

	objects, err := client.ListObjectsV2(r.Context(), &s3.ListObjectsV2Input{
		Bucket:            aws.String(s3Bucket),
		Prefix:            aws.String(prefix),
		Delimiter:         aws.String("/"),
		MaxKeys:           aws.Int32(limit),
		ContinuationToken: continuationToken,
	})

	if err != nil {
		utils.ResponseError(w, err)
		return
	}

	result := schema.BrowseObjectResult{
		Prefixes:  []string{},
		Objects:   []schema.BrowserObject{},
		Prefix:    prefix,
		NextToken: objects.NextContinuationToken,
	}

	for _, prefix := range objects.CommonPrefixes {
		result.Prefixes = append(result.Prefixes, *prefix.Prefix)
	}

	for _, object := range objects.Contents {
		key := strings.TrimPrefix(*object.Key, prefix)
		if key == "" {
			continue
		}

		result.Objects = append(result.Objects, schema.BrowserObject{
			ObjectKey:    &key,
			LastModified: object.LastModified,
			Size:         object.Size,
			Url:          browseObjectURL(bucket, *object.Key),
		})
	}

	utils.ResponseSuccess(w, result)
}

// SearchObjects answers GET /search/{bucket}?q=&prefix=. S3 has no
// server-side search; this is a bounded walk of ListObjectsV2 WITHOUT a
// delimiter under prefix (unlike GetObjects, which passes one to stop at one
// level), keeping every key whose relative-to-prefix key
// contains q case-insensitively. The walk stops at the first of: the match
// cap, the scan-page cap, or end of listing — Truncated/Reason in the
// response say which, so the UI can tell the caller to narrow the search.
//
// This has its own route rather than living under /browse/{bucket}/{key...}
// specifically so a literal "search" segment can never shadow an object of
// that name — see GET /browse/{bucket}/archive for the trade this avoids
// repeating.
func (b *Browse) SearchObjects(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	bucket := r.PathValue("bucket")
	q := query.Get("q")
	prefix := query.Get("prefix")

	if utf8.RuneCountInString(q) < minSearchQuery {
		utils.ResponseErrorStatus(w, fmt.Errorf("q must be at least %d characters", minSearchQuery), http.StatusBadRequest)
		return
	}

	client, s3Bucket, err := getS3Client(utils.ClusterFrom(r.Context()), bucket)
	if err != nil {
		utils.ResponseError(w, err)
		return
	}

	result := schema.SearchObjectsResult{
		Objects: []schema.BrowserObject{},
		Prefix:  prefix,
		Query:   q,
	}

	needle := strings.ToLower(q)

	var token *string
	for pages := 0; pages < searchMaxPages; pages++ {
		out, err := client.ListObjectsV2(r.Context(), &s3.ListObjectsV2Input{
			Bucket:            aws.String(s3Bucket),
			Prefix:            aws.String(prefix),
			MaxKeys:           aws.Int32(searchPageSize),
			ContinuationToken: token,
		})
		if err != nil {
			utils.ResponseError(w, err)
			return
		}

		for _, obj := range out.Contents {
			result.Scanned++

			full := *obj.Key
			rel := strings.TrimPrefix(full, prefix)
			if rel == "" || strings.HasSuffix(rel, "/") {
				// Folder marker (zero-length key ending in "/"), or the
				// prefix itself: not a real object, skip it.
				continue
			}
			if !strings.Contains(strings.ToLower(rel), needle) {
				continue
			}

			result.Objects = append(result.Objects, schema.BrowserObject{
				ObjectKey:    &rel,
				LastModified: obj.LastModified,
				Size:         obj.Size,
				Url:          browseObjectURL(bucket, full),
			})
			if len(result.Objects) >= maxSearchMatches {
				result.Truncated, result.Reason = true, "matches"
				utils.ResponseSuccess(w, result)
				return
			}
		}

		if out.NextContinuationToken == nil {
			utils.ResponseSuccess(w, result)
			return
		}
		token = out.NextContinuationToken
	}

	result.Truncated, result.Reason = true, "scan"
	utils.ResponseSuccess(w, result)
}

func (b *Browse) GetOneObject(w http.ResponseWriter, r *http.Request) {
	bucket := r.PathValue("bucket")
	key := r.PathValue("key")
	queryParams := r.URL.Query()
	view := queryParams.Get("view") == "1"
	download := queryParams.Get("dl") == "1"

	client, s3Bucket, err := getS3Client(utils.ClusterFrom(r.Context()), bucket)
	if err != nil {
		utils.ResponseError(w, err)
		return
	}

	if !view && !download {
		object, err := client.HeadObject(r.Context(), &s3.HeadObjectInput{
			Bucket: aws.String(s3Bucket),
			Key:    aws.String(key),
		})
		if err != nil {
			if isNotFoundErr(err) {
				utils.ResponseErrorStatus(w, err, http.StatusNotFound)
				return
			}
			utils.ResponseError(w, err)
			return
		}
		utils.ResponseSuccess(w, object)
		return
	}

	input := &s3.GetObjectInput{
		Bucket: aws.String(s3Bucket),
		Key:    aws.String(key),
	}
	if rng := singleByteRange(r.Header); rng != "" {
		input.Range = aws.String(rng)
	}
	object, err := client.GetObject(r.Context(), input)

	if err != nil {
		var ae smithy.APIError
		if errors.As(err, &ae) {
			switch ae.ErrorCode() {
			case "NoSuchKey":
				utils.ResponseErrorStatus(w, err, http.StatusNotFound)
				return
			case "InvalidRange":
				utils.ResponseErrorStatus(w, err, http.StatusRequestedRangeNotSatisfiable)
				return
			}
		}

		utils.ResponseError(w, err)
		return
	}

	defer object.Body.Close()
	keys := strings.Split(key, "/")

	if download {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Disposition", contentDispositionAttachment(keys[len(keys)-1]))
	}

	w.Header().Set("Cache-Control", "max-age=86400")
	w.Header().Set("Accept-Ranges", "bytes")
	if object.LastModified != nil {
		w.Header().Set("Last-Modified", object.LastModified.Format(time.RFC1123))
	}

	stored := ""
	if object.ContentType != nil {
		stored = *object.ContentType
	}

	// Always: never let the browser second-guess the type we send.
	w.Header().Set("X-Content-Type-Options", "nosniff")

	if isInlineSafe(stored) {
		w.Header().Set("Content-Type", stored)
	} else {
		// Unknown or scriptable: hand it to the user as a file rather than
		// rendering it on this origin.
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Disposition", contentDispositionAttachment(keys[len(keys)-1]))
	}

	// This body is rendered inside the console's own media viewer (an
	// <iframe> for PDFs), so it must be framable by us. The global
	// X-Frame-Options: DENY from middleware.SecurityHeaders is correct for the
	// console's own HTML but forbids framing by *anyone*, same-origin
	// included — which is what left PDF previews blank. Narrow it to
	// SAMEORIGIN here, and express the same rule for modern browsers with
	// frame-ancestors 'self'. Another site still cannot frame this.
	w.Header().Set("X-Frame-Options", "SAMEORIGIN")

	// Defence in depth: even a type on the allowlist is served with an empty
	// origin and no script execution, so a mislabelled body cannot act.
	w.Header().Set("Content-Security-Policy", objectViewCSP(stored))

	if object.ContentLength != nil {
		w.Header().Set("Content-Length", strconv.FormatInt(*object.ContentLength, 10))
	}
	if object.ETag != nil {
		w.Header().Set("Etag", *object.ETag)
	}
	// Last, because a header set after WriteHeader is silently dropped.
	if object.ContentRange != nil {
		w.Header().Set("Content-Range", *object.ContentRange)
		w.WriteHeader(http.StatusPartialContent)
	}

	if _, err := io.Copy(w, object.Body); err != nil {
		// The status, Content-Type and Content-Length are already committed —
		// see the same reasoning in DownloadArchive. Writing an error here
		// would append text to a partial object body and hand the user a
		// silently corrupted file. A truncated response that disagrees with
		// Content-Length is a detectable transport error; a corrupt file is not.
		log.Printf("stream object %q from bucket %q: %v", key, bucket, err)
		return
	}
}

// resolveUploadContentType recovers a meaningful Content-Type from the
// object key's extension when the browser's multipart part carried none —
// either empty or the generic "application/octet-stream" default, which is
// what a browser sends when File.type is empty. File.type is empty for any
// extension the OS's local mime database does not know, a common gap for
// .svg, .webp, .avif and .ico (frontend's `mime/lite` has the same gap for
// .ico, which is why this is resolved server-side with the Go stdlib's
// mime.TypeByExtension instead). A non-empty, non-generic contentType from
// the browser is preserved unchanged.
func resolveUploadContentType(contentType, key string) string {
	if contentType == "" || contentType == "application/octet-stream" {
		if guessed := mime.TypeByExtension(path.Ext(key)); guessed != "" {
			return guessed
		}
	}
	return contentType
}

func (b *Browse) PutObject(w http.ResponseWriter, r *http.Request) {
	bucket := r.PathValue("bucket")
	key := r.PathValue("key")
	isDirectory := strings.HasSuffix(key, "/")

	// Reject before ParseMultipartForm buffers anything. Answering while the
	// browser is still streaming is the only way it can read the status at all
	// — once the handler returns without consuming the body, the server closes
	// the connection and the browser reports an opaque network error instead.
	limit := maxUploadBytes()
	if r.ContentLength > limit {
		utils.ResponseErrorStatus(w, fmt.Errorf(
			"upload is too large: %d bytes exceeds the %d MB limit (raise MAX_UPLOAD_SIZE_MB, and any body-size limit on your reverse proxy)",
			r.ContentLength, limit>>20,
		), http.StatusRequestEntityTooLarge)
		return
	}

	// Belt to the Content-Length suspenders: a client that lies about or omits
	// its length is still cut off at the ceiling, and MaxBytesReader makes the
	// overflow surface as a read error from FormFile rather than as unbounded
	// buffering.
	r.Body = http.MaxBytesReader(w, r.Body, limit)

	// Parse explicitly with a small memory budget. r.FormFile would otherwise
	// call ParseMultipartForm(32 MiB), holding up to 32 MiB per concurrent
	// upload in RAM; 4 MiB is enough for the form's non-file fields and pushes
	// the payload to the temp directory, which the runtime image has.
	if err := r.ParseMultipartForm(4 << 20); err != nil && !isDirectory {
		drainRequestBody(r)
		utils.ResponseError(w, fmt.Errorf("cannot read upload: %w", err))
		return
	}

	file, headers, err := r.FormFile("file")
	if err != nil && !isDirectory {
		drainRequestBody(r)
		utils.ResponseError(w, fmt.Errorf("cannot read uploaded file: %w", err))
		return
	}

	if file != nil {
		defer file.Close()
	}

	client, s3Bucket, err := getS3Client(utils.ClusterFrom(r.Context()), bucket)
	if err != nil {
		drainRequestBody(r)
		utils.ResponseError(w, err)
		return
	}

	var contentType string = ""
	var size int64 = 0

	if file != nil {
		contentType = headers.Header.Get("Content-Type")
		size = headers.Size
	}

	contentType = resolveUploadContentType(contentType, key)

	result, err := client.PutObject(r.Context(), &s3.PutObjectInput{
		Bucket:        aws.String(s3Bucket),
		Key:           aws.String(key),
		Body:          file,
		ContentLength: aws.Int64(size),
		ContentType:   aws.String(contentType),
	})

	if err != nil {
		drainRequestBody(r)
		utils.ResponseError(w, fmt.Errorf("cannot put object: %w", err))
		return
	}

	notifyListing(utils.ClusterFrom(r.Context()), bucket)
	utils.ResponseSuccess(w, result)
}

func (b *Browse) DeleteObject(w http.ResponseWriter, r *http.Request) {
	bucket := r.PathValue("bucket")
	key := r.PathValue("key")
	recursive := r.URL.Query().Get("recursive") == "true"
	isDirectory := strings.HasSuffix(key, "/")

	client, s3Bucket, err := getS3Client(utils.ClusterFrom(r.Context()), bucket)
	if err != nil {
		utils.ResponseError(w, err)
		return
	}

	// Delete directory and its content
	if isDirectory && recursive {
		var deleted int
		// Initialized non-nil so the JSON response always carries "errors":[]
		// rather than "errors":null when nothing failed — a nil slice
		// marshals to null, and the frontend calls .map/.length on this
		// field unconditionally.
		failed := []map[string]string{}
		var continuationToken *string

		for {
			objects, err := client.ListObjectsV2(r.Context(), &s3.ListObjectsV2Input{
				Bucket:            aws.String(s3Bucket),
				Prefix:            aws.String(key),
				ContinuationToken: continuationToken,
			})
			if err != nil {
				utils.ResponseError(w, err)
				return
			}

			keys := make([]types.ObjectIdentifier, 0, len(objects.Contents))
			for _, object := range objects.Contents {
				keys = append(keys, types.ObjectIdentifier{Key: object.Key})
			}

			for _, batch := range chunkObjectIdentifiers(keys, maxListKeys) {
				res, err := client.DeleteObjects(r.Context(), &s3.DeleteObjectsInput{
					Bucket: aws.String(s3Bucket),
					Delete: &types.Delete{Objects: batch},
				})
				if err != nil {
					utils.ResponseError(w, fmt.Errorf("cannot delete object: %w", err))
					return
				}
				deleted += len(res.Deleted)
				failed = append(failed, deleteErrorsToList(res.Errors)...)
			}

			if objects.IsTruncated == nil || !*objects.IsTruncated {
				break
			}
			if objects.NextContinuationToken == nil {
				break
			}
			continuationToken = objects.NextContinuationToken
		}

		notifyListing(utils.ClusterFrom(r.Context()), bucket)
		utils.ResponseSuccess(w, map[string]any{"deleted": deleted, "errors": failed})
		return
	}

	// Delete single object
	res, err := client.DeleteObject(r.Context(), &s3.DeleteObjectInput{
		Bucket: aws.String(s3Bucket),
		Key:    aws.String(key),
	})

	if err != nil {
		utils.ResponseError(w, fmt.Errorf("cannot delete object: %w", err))
		return
	}

	notifyListing(utils.ClusterFrom(r.Context()), bucket)
	utils.ResponseSuccess(w, res)
}

// POST /browse/{bucket}  body: {"action":"delete","keys":["a","b/c",...]}
func (b *Browse) BulkDeleteObjects(w http.ResponseWriter, r *http.Request) {
	bucket := r.PathValue("bucket")
	var body struct {
		Action string   `json:"action"`
		Keys   []string `json:"keys"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		utils.ResponseError(w, err)
		return
	}
	if body.Action != "delete" {
		utils.ResponseErrorStatus(w, fmt.Errorf("unsupported action %q", body.Action), http.StatusBadRequest)
		return
	}
	if len(body.Keys) == 0 {
		utils.ResponseSuccess(w, map[string]any{"deleted": 0, "errors": []any{}})
		return
	}
	if len(body.Keys) > maxListKeys {
		utils.ResponseErrorStatus(w, fmt.Errorf("too many keys: %d (max %d)", len(body.Keys), maxListKeys), http.StatusBadRequest)
		return
	}

	client, s3Bucket, err := getS3Client(utils.ClusterFrom(r.Context()), bucket)
	if err != nil {
		utils.ResponseError(w, err)
		return
	}

	ids := make([]types.ObjectIdentifier, 0, len(body.Keys))
	for _, k := range body.Keys {
		ids = append(ids, types.ObjectIdentifier{Key: aws.String(k)})
	}

	deleted := 0
	// Initialized non-nil so the JSON response always carries "errors":[]
	// rather than "errors":null when nothing failed — a nil slice marshals
	// to null, and the frontend calls .map/.length on this field
	// unconditionally.
	failed := []map[string]string{}
	for _, batch := range chunkObjectIdentifiers(ids, maxListKeys) {
		res, err := client.DeleteObjects(r.Context(), &s3.DeleteObjectsInput{
			Bucket: aws.String(s3Bucket),
			Delete: &types.Delete{Objects: batch},
		})
		if err != nil {
			utils.ResponseError(w, fmt.Errorf("cannot delete objects: %w", err))
			return
		}
		deleted += len(res.Deleted)
		failed = append(failed, deleteErrorsToList(res.Errors)...)
	}
	notifyListing(utils.ClusterFrom(r.Context()), bucket)
	utils.ResponseSuccess(w, map[string]any{"deleted": deleted, "errors": failed})
}

// downloadToken is what utils.Cache stores under downloadTokenCacheKey(token).
// It is a bearer credential — short-lived, single-use, and bound to the cluster,
// bucket and session that minted it — so a leaked archive URL cannot be
// replayed or reused for a different cluster, bucket or user. Loosening any of those
// three properties makes the archive URL shareable.
type downloadToken struct {
	Cluster  string
	Bucket   string
	Keys     []string
	Username string
}

// downloadTokenTTL is how long a minted token remains valid before the
// browser must have started the GET that streams the archive.
const downloadTokenTTL = 60 * time.Second

func downloadTokenCacheKey(token string) string {
	return "dlzip:" + token
}

// POST /browse/download-token  body: {"bucket":"...","keys":["a","b/c",...]}
//
// Mints a short-lived, single-use, bucket+user-bound token that authorises
// GET /browse/{bucket}/archive. This is deliberately a SEPARATE route from
// POST /browse/{bucket} (which serves BulkDeleteObjects's delete action):
// folding this into that route would force the viewer carve-out in
// isViewerAllowed to also allow delete. Never merge them.
//
// A native browser download cannot send the X-CSRF-Token header that a
// mutating request normally requires, and the selected key list is too large
// to fit in a URL — so minting happens over a normal POST (via the JS `api`
// client, which does attach the CSRF header), and the archive itself is
// fetched with a plain GET navigation carrying only this token.
func (b *Browse) CreateDownloadToken(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Bucket string   `json:"bucket"`
		Keys   []string `json:"keys"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		utils.ResponseError(w, err)
		return
	}
	if body.Bucket == "" {
		utils.ResponseErrorStatus(w, fmt.Errorf("bucket is required"), http.StatusBadRequest)
		return
	}
	if len(body.Keys) == 0 {
		utils.ResponseErrorStatus(w, fmt.Errorf("keys are required"), http.StatusBadRequest)
		return
	}
	if len(body.Keys) > maxListKeys {
		utils.ResponseErrorStatus(w, fmt.Errorf("too many keys: %d (max %d)", len(body.Keys), maxListKeys), http.StatusBadRequest)
		return
	}

	tokenBytes := make([]byte, 32)
	if _, err := rand.Read(tokenBytes); err != nil {
		utils.ResponseError(w, fmt.Errorf("cannot generate download token: %w", err))
		return
	}
	token := hex.EncodeToString(tokenBytes)

	username, _ := utils.Session.Get(r, "username").(string)

	utils.Cache.Set(downloadTokenCacheKey(token), downloadToken{
		Cluster:  utils.ClusterFrom(r.Context()).ID,
		Bucket:   body.Bucket,
		Keys:     body.Keys,
		Username: username,
	}, downloadTokenTTL)

	utils.ResponseSuccess(w, map[string]any{"token": token})
}

// GET /browse/{bucket}/archive?token=<token> — streams the objects named by a
// token minted via CreateDownloadToken as a single ZIP.
//
// The HTTP status is committed the moment the first byte is written below, so
// everything that can still fail with a clean HTTP error status (missing/
// invalid/expired/mismatched token, cannot reach S3) MUST be checked before
// zip.NewWriter starts writing. After that point, a failure on an individual
// object can only be reported inside the archive itself
// (DOWNLOAD-ERRORS.txt) — there is no way to turn a 200 already sent into an
// error status.
func (b *Browse) DownloadArchive(w http.ResponseWriter, r *http.Request) {
	bucket := r.PathValue("bucket")
	token := r.URL.Query().Get("token")
	if token == "" {
		utils.ResponseErrorStatus(w, fmt.Errorf("token is required"), http.StatusBadRequest)
		return
	}

	cacheKey := downloadTokenCacheKey(token)
	cached := utils.Cache.Get(cacheKey)
	if cached == nil {
		utils.ResponseErrorStatus(w, fmt.Errorf("download link expired"), http.StatusNotFound)
		return
	}
	dl := cached.(downloadToken)

	// Single-use: invalidate immediately after a successful lookup (by
	// overwriting the entry with an already-expired TTL) so a leaked or
	// replayed URL cannot be used twice, regardless of what the
	// bucket/username check below decides.
	utils.Cache.Set(cacheKey, dl, -time.Second)

	username, _ := utils.Session.Get(r, "username").(string)
	if dl.Cluster != utils.ClusterFrom(r.Context()).ID || dl.Bucket != bucket || dl.Username != username {
		utils.ResponseErrorStatus(w, fmt.Errorf("token is not valid for this bucket/user"), http.StatusForbidden)
		return
	}

	client, s3Bucket, err := getS3Client(utils.ClusterFrom(r.Context()), bucket)
	if err != nil {
		utils.ResponseError(w, err)
		return
	}

	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", contentDispositionAttachment(bucket+"-objects.zip"))
	w.Header().Set("Cache-Control", "no-store")

	entryNames, renamedEntries := archiveEntryNames(dl.Keys)

	// From here on the status is committed — see the function comment.
	zw := zip.NewWriter(w)

	var failures []string
	for _, key := range dl.Keys {
		if err := r.Context().Err(); err != nil {
			// The client disconnected or the request was cancelled: stop
			// doing work immediately rather than fetching more objects
			// nobody will receive.
			break
		}

		obj, err := client.GetObject(r.Context(), &s3.GetObjectInput{
			Bucket: aws.String(s3Bucket),
			Key:    aws.String(key),
		})
		if err != nil {
			log.Printf("download archive: cannot get object %q from bucket %q: %v", key, bucket, err)
			failures = append(failures, fmt.Sprintf("%s: %v", key, err))
			continue
		}

		entryWriter, err := zw.Create(entryNames[key])
		if err != nil {
			obj.Body.Close()
			log.Printf("download archive: cannot create zip entry for %q: %v", key, err)
			failures = append(failures, fmt.Sprintf("%s: %v", key, err))
			continue
		}

		_, err = io.Copy(entryWriter, obj.Body)
		obj.Body.Close()
		if err != nil {
			log.Printf("download archive: cannot copy object %q into archive: %v", key, err)
			failures = append(failures, fmt.Sprintf("%s: %v", key, err))
		}
	}

	if len(failures) > 0 {
		if entryWriter, err := zw.Create("DOWNLOAD-ERRORS.txt"); err == nil {
			body := "The following objects could not be added to this archive:\n\n" +
				strings.Join(failures, "\n") + "\n"
			io.WriteString(entryWriter, body)
		}
	}

	if len(renamedEntries) > 0 {
		if entryWriter, err := zw.Create("RENAMED-ENTRIES.txt"); err == nil {
			body := "These object keys contained path segments that are unsafe inside an archive\n" +
				"(for example \"..\", a leading \"/\", or a drive letter), or collided with another\n" +
				"entry. They were renamed so that extracting this archive cannot write outside\n" +
				"the directory you extract it into. The objects themselves are unchanged.\n\n" +
				strings.Join(renamedEntries, "\n") + "\n"
			io.WriteString(entryWriter, body)
		}
	}

	// zw.Close's error is best-effort: the client may have already
	// disconnected, and the HTTP status is already committed either way.
	_ = zw.Close()
}

// stripCommonKeyPrefix computes the archive entry name for each key by
// removing the longest common directory prefix shared by all of them, so
// selecting several files that live under the same folder (e.g.
// "assets/css/main.css", "assets/css/vars.css") doesn't repeat that folder
// in every archive entry name ("main.css", "vars.css" instead). Collision-
// free by construction: stripping only ever removes a prefix all keys share,
// so any two keys that still differ after their common directory do so on
// the remaining, distinct portion of the key.
func stripCommonKeyPrefix(keys []string) map[string]string {
	entries := make(map[string]string, len(keys))
	prefix := commonDirPrefix(keys)
	for _, k := range keys {
		name := strings.TrimPrefix(k, prefix)
		if name == "" {
			name = path.Base(k)
		}
		entries[k] = name
	}
	return entries
}

// safeZipEntryName converts a proposed archive entry name into one that can
// only ever extract *inside* the extraction directory.
//
// Object keys are arbitrary UTF-8 and are attacker-controlled: anyone with S3
// write access to the bucket — not necessarily a user of this console — can
// store an object literally named "../../../.ssh/authorized_keys". Writing that
// verbatim into a zip makes THIS SERVICE the producer of a zip-slip archive,
// with our own operator as the victim when they extract it. Some extractors
// strip such names; we do not get to depend on which tool the operator uses.
//
// The rules, in order:
//   - backslashes become forward slashes (Windows extractors treat "\" as a
//     separator, so "..\..\x" is the same attack in a different costume)
//   - a leading drive letter ("C:") or UNC prefix is dropped
//   - the path is split on "/" and every "", "." and ".." segment is discarded,
//     which also makes the result relative
//   - segments are rejoined with "/"
//
// Returns the safe name and whether anything was changed. An input that
// sanitises away to nothing returns ("", true); the caller substitutes a
// placeholder — see archiveEntryNames.
func safeZipEntryName(name string) (string, bool) {
	normalized := strings.ReplaceAll(name, "\\", "/")

	segments := strings.Split(normalized, "/")
	safe := make([]string, 0, len(segments))
	for i, seg := range segments {
		if i == 0 && strings.HasSuffix(seg, ":") {
			// Drive letter (e.g. "C:") or similar — drop it.
			continue
		}
		if seg == "" || seg == "." || seg == ".." {
			continue
		}
		safe = append(safe, seg)
	}

	result := strings.Join(safe, "/")
	return result, result != name
}

// archiveEntryNames maps each object key to the name it will carry inside the
// archive: the existing common-prefix trim, then safeZipEntryName, then
// de-duplication.
//
// De-duplication is a security requirement, not tidiness. Two distinct keys can
// sanitise to the same name ("a/../x.txt" and "x.txt" both become "x.txt"), and
// a zip holding two entries with one name extracts by overwriting — an
// overwrite primitive inside the target directory, and plain data loss even
// for benign keys.
//
// Iterates `keys` in order so the result is deterministic; the returned
// `renamed` slice lists every key whose name had to change, for the archive's
// notes file.
func archiveEntryNames(keys []string) (names map[string]string, renamed []string) {
	base := stripCommonKeyPrefix(keys)
	names = make(map[string]string, len(keys))
	used := make(map[string]bool, len(keys))

	for _, k := range keys {
		candidate, changed := safeZipEntryName(base[k])
		if candidate == "" {
			candidate = "unnamed"
			changed = true
		}

		final := candidate
		if used[final] {
			ext := path.Ext(candidate)
			stem := strings.TrimSuffix(candidate, ext)
			for n := 2; ; n++ {
				final = fmt.Sprintf("%s (%d)%s", stem, n, ext)
				if !used[final] {
					break
				}
			}
			changed = true
		}

		used[final] = true
		names[k] = final
		if changed {
			renamed = append(renamed, k)
		}
	}

	return names, renamed
}

// commonDirPrefix returns the longest prefix shared by every key, trimmed
// back to the last '/' so it never cuts a filename in half (e.g. "report1"
// and "report2" share "report", but that is not a directory).
func commonDirPrefix(keys []string) string {
	if len(keys) == 0 {
		return ""
	}
	prefix := keys[0]
	for _, k := range keys[1:] {
		prefix = commonStringPrefix(prefix, k)
		if prefix == "" {
			break
		}
	}
	if idx := strings.LastIndex(prefix, "/"); idx >= 0 {
		return prefix[:idx+1]
	}
	return ""
}

// commonStringPrefix returns the longest common byte-wise prefix of a and b.
func commonStringPrefix(a, b string) string {
	n := len(a)
	if len(b) < n {
		n = len(b)
	}
	i := 0
	for i < n && a[i] == b[i] {
		i++
	}
	return a[:i]
}

// GET /multipart/{bucket} — list unfinished multipart uploads for a bucket.
func (b *Browse) ListMultipartUploads(w http.ResponseWriter, r *http.Request) {
	bucket := r.PathValue("bucket")
	client, s3Bucket, err := getS3Client(utils.ClusterFrom(r.Context()), bucket)
	if err != nil {
		utils.ResponseError(w, err)
		return
	}
	out, err := client.ListMultipartUploads(r.Context(), &s3.ListMultipartUploadsInput{
		Bucket: aws.String(s3Bucket),
	})
	if err != nil {
		utils.ResponseError(w, fmt.Errorf("cannot list multipart uploads: %w", err))
		return
	}
	type upload struct {
		Key       string     `json:"key"`
		UploadID  string     `json:"uploadId"`
		Initiated *time.Time `json:"initiated"`
	}
	uploads := make([]upload, 0, len(out.Uploads))
	for _, u := range out.Uploads {
		uploads = append(uploads, upload{
			Key:       aws.ToString(u.Key),
			UploadID:  aws.ToString(u.UploadId),
			Initiated: u.Initiated,
		})
	}
	utils.ResponseSuccess(w, map[string]any{"uploads": uploads})
}

// DELETE /multipart/{bucket}?key=<key>&uploadId=<id>  — abort one
// DELETE /multipart/{bucket}?all=true                 — abort all
func (b *Browse) AbortMultipartUpload(w http.ResponseWriter, r *http.Request) {
	bucket := r.PathValue("bucket")
	q := r.URL.Query()
	client, s3Bucket, err := getS3Client(utils.ClusterFrom(r.Context()), bucket)
	if err != nil {
		utils.ResponseError(w, err)
		return
	}

	abort := func(key, uploadID string) error {
		_, err := client.AbortMultipartUpload(r.Context(), &s3.AbortMultipartUploadInput{
			Bucket:   aws.String(s3Bucket),
			Key:      aws.String(key),
			UploadId: aws.String(uploadID),
		})
		return err
	}

	if q.Get("all") == "true" {
		out, err := client.ListMultipartUploads(r.Context(), &s3.ListMultipartUploadsInput{
			Bucket: aws.String(s3Bucket),
		})
		if err != nil {
			utils.ResponseError(w, fmt.Errorf("cannot list multipart uploads: %w", err))
			return
		}
		aborted := 0
		for _, u := range out.Uploads {
			if err := abort(aws.ToString(u.Key), aws.ToString(u.UploadId)); err != nil {
				utils.ResponseError(w, fmt.Errorf("cannot abort upload: %w", err))
				return
			}
			aborted++
		}
		utils.ResponseSuccess(w, map[string]int{"aborted": aborted})
		return
	}

	key, uploadID := q.Get("key"), q.Get("uploadId")
	if key == "" || uploadID == "" {
		utils.ResponseErrorStatus(w, fmt.Errorf("key and uploadId are required (or all=true)"), http.StatusBadRequest)
		return
	}
	if err := abort(key, uploadID); err != nil {
		utils.ResponseError(w, fmt.Errorf("cannot abort upload: %w", err))
		return
	}
	utils.ResponseSuccess(w, map[string]int{"aborted": 1})
}

// GET /share/{bucket}/{key...}?expires=<seconds> — presigned GET link.
func (b *Browse) ShareObject(w http.ResponseWriter, r *http.Request) {
	cluster := utils.ClusterFrom(r.Context())
	if !cluster.IsSharingEnabled() {
		utils.ResponseErrorStatus(w, fmt.Errorf("sharing is not enabled (set S3_PUBLIC_ENDPOINT_URL)"), http.StatusNotImplemented)
		return
	}
	bucket := r.PathValue("bucket")
	key := r.PathValue("key")

	const def, max = 3600, 604800 // 1h default, 7d cap (SigV4 ceiling)
	expires := def
	if v, err := strconv.Atoi(r.URL.Query().Get("expires")); err == nil && v > 0 {
		expires = v
	}
	if expires > max {
		expires = max
	}

	client, s3Bucket, err := getS3ClientForEndpoint(cluster, bucket, cluster.GetS3PublicEndpoint())
	if err != nil {
		utils.ResponseError(w, err)
		return
	}
	presign := s3.NewPresignClient(client)
	req, err := presign.PresignGetObject(r.Context(), &s3.GetObjectInput{
		Bucket: aws.String(s3Bucket),
		Key:    aws.String(key),
	}, s3.WithPresignExpires(time.Duration(expires)*time.Second))
	if err != nil {
		utils.ResponseError(w, fmt.Errorf("cannot presign object: %w", err))
		return
	}
	utils.ResponseSuccess(w, map[string]any{
		"url":            req.URL,
		"expiresSeconds": expires,
	})
}

// maxListKeys is the S3 per-request cap for both ListObjectsV2 results and
// DeleteObjects inputs. Garage follows the S3 API here.
const maxListKeys = 1000

// Search caps for SearchObjects. S3 has no search primitive; a search is a
// bounded walk of ListObjectsV2 without a delimiter. Both caps are hard: the
// response says which one stopped the walk so the UI can tell the user to
// narrow it.
const (
	maxSearchMatches = 200
	minSearchQuery   = 2
)

// searchPageSize and searchMaxPages are the per-page size and page-count caps
// for SearchObjects's walk (default: 1000 × 20 = 20,000 keys scanned at
// most). They are vars, not consts, purely so tests can shrink them to
// exercise the scan cap without actually walking 20,000 keys; production
// code never assigns to them.
var (
	searchPageSize int32 = maxListKeys
	searchMaxPages       = 20
)

// normalizeListLimit clamps a caller-supplied page size into the range the S3
// API accepts. Invalid, absent, zero, or negative values fall back to 100;
// anything above the S3 cap is clamped to it.
func normalizeListLimit(raw string) int32 {
	limit, err := strconv.Atoi(raw)
	if err != nil || limit <= 0 {
		return 100
	}
	if limit > maxListKeys {
		return maxListKeys
	}
	return int32(limit)
}

// isNotFoundErr reports whether an S3 error means "this object does not exist".
//
// The two codes are NOT interchangeable. GetObject returns NoSuchKey with an
// XML error document; HEAD has no response body, so aws-sdk-go-v2 synthesizes
// NotFound instead. A caller that matches only one of them silently misses the
// other — which is why the HEAD branch used to answer 500 for a missing object.
func isNotFoundErr(err error) bool {
	var ae smithy.APIError
	if !errors.As(err, &ae) {
		return false
	}
	switch ae.ErrorCode() {
	case "NotFound", "NoSuchKey":
		return true
	}
	return false
}

// defaultMaxUploadBytes caps a single browser upload. The whole body is
// buffered by ParseMultipartForm before any of it reaches Garage, so this is a
// real memory/disk commitment per concurrent upload, not a policy knob. 512 MiB
// is generous for a browser form post; anything larger belongs in a multipart
// S3 upload (deferred — D2b).
const defaultMaxUploadBytes int64 = 512 << 20

// maxUploadBytes returns the configured single-upload ceiling in bytes.
//
// MAX_UPLOAD_SIZE_MB is read as whole megabytes because that is the unit an
// operator matches against their reverse proxy (nginx client_max_body_size,
// Caddy request_body max_size). A missing, unparseable, zero or negative value
// falls back to the default rather than disabling the limit: an accidental
// typo must not turn the cap off.
func maxUploadBytes() int64 {
	raw := utils.GetEnv("MAX_UPLOAD_SIZE_MB", "")
	mb, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || mb <= 0 {
		return defaultMaxUploadBytes
	}
	return mb << 20
}

// drainRequestBody consumes and discards whatever is left of the request body.
//
// Go's HTTP server only auto-drains a small unread remainder before deciding to
// close the connection. When a handler answers a large upload with an error and
// returns, the socket is reset while the browser is still writing, and the
// browser surfaces "NetworkError"/"Failed to fetch" instead of the status and
// message the handler actually sent. Draining first lets the response through.
// The read is already bounded by the MaxBytesReader installed in PutObject.
func drainRequestBody(r *http.Request) {
	if r.Body == nil {
		return
	}
	_, _ = io.Copy(io.Discard, r.Body)
}

// chunkObjectIdentifiers splits keys into batches no larger than the
// DeleteObjects per-request cap.
func chunkObjectIdentifiers(keys []types.ObjectIdentifier, size int) [][]types.ObjectIdentifier {
	if size <= 0 {
		size = maxListKeys
	}
	var batches [][]types.ObjectIdentifier
	for start := 0; start < len(keys); start += size {
		end := start + size
		if end > len(keys) {
			end = len(keys)
		}
		batches = append(batches, keys[start:end])
	}
	return batches
}

// deleteErrorsToList converts S3 per-object delete errors into a flat,
// JSON-friendly slice. Reports ALL failures, not just the first.
func deleteErrorsToList(errs []types.Error) []map[string]string {
	out := make([]map[string]string, 0, len(errs))
	for _, e := range errs {
		out = append(out, map[string]string{
			"key":     aws.ToString(e.Key),
			"message": aws.ToString(e.Message),
		})
	}
	return out
}

// browseObjectURL builds the API path for an object, percent-encoding both the
// bucket and the key so that keys containing '?', '#', '%', '+', or spaces
// survive the round trip. Each path segment is escaped individually; the '/'
// separators between segments stay literal so the {key...} wildcard still
// matches them.
func browseObjectURL(bucket, key string) string {
	segments := strings.Split(key, "/")
	for i, segment := range segments {
		segments[i] = url.PathEscape(segment)
	}
	return "/browse/" + url.PathEscape(bucket) + "/" + strings.Join(segments, "/")
}

// contentDispositionAttachment builds a Content-Disposition header value that
// survives filenames containing spaces, quotes, semicolons, or non-ASCII
// characters.
func contentDispositionAttachment(filename string) string {
	if disposition := mime.FormatMediaType("attachment", map[string]string{
		"filename": filename,
	}); disposition != "" {
		return disposition
	}
	// FormatMediaType rejects values that are not valid UTF-8. Fall back to a
	// percent-encoded RFC 5987 parameter.
	return "attachment; filename*=UTF-8''" + url.PathEscape(filename)
}

// inlineSafeContentTypes are the only stored content types we will let a
// browser render in place on this application's own origin.
//
// Everything else is served as an attachment, because an object body is
// caller-controlled data: anyone with S3 write access to a bucket chooses its
// content type, and an HTML-ish type rendered here would execute script inside
// the console's origin — able to drive authenticated API calls and read the
// deliberately non-HttpOnly csrf_token cookie. Note SVG is NOT here: it is an
// XML document that can carry <script>.
var inlineSafeContentTypes = map[string]bool{
	"image/png":                true,
	"image/jpeg":               true,
	"image/gif":                true,
	"image/webp":               true,
	"image/avif":               true,
	"image/bmp":                true,
	"image/x-icon":             true,
	"image/vnd.microsoft.icon": true,
	"text/plain":               true,
	"application/pdf":          true,
	"video/mp4":                true,
	"video/webm":               true,
	"audio/mpeg":               true,
	"audio/ogg":                true,
	"audio/wav":                true,
}

// isInlineSafe reports whether a stored content type may be rendered inline.
// Parameters (charset, boundary) are stripped and case normalised, so
// "TEXT/PLAIN; charset=utf-8" matches. A parse error returns false — fail closed.
func isInlineSafe(contentType string) bool {
	mediaType, _, err := mime.ParseMediaType(contentType)
	if err != nil {
		return false
	}
	return inlineSafeContentTypes[strings.ToLower(mediaType)]
}

// singleByteRange returns the request's Range header when it names exactly
// one byte range and no If-Range accompanies it; otherwise "" (serve the
// whole object). RFC 9110 §14.2 lets a server ignore Range, and S3 has no
// multipart/byteranges. If-Range disables ranges because GetObject has no
// If-Range field and checking it would need a second request; browsers' first
// media request carries none, so seeking still works (plan 064).
func singleByteRange(h http.Header) string {
	if h.Get("If-Range") != "" {
		return ""
	}
	value := h.Get("Range")
	spec, ok := strings.CutPrefix(value, "bytes=")
	if !ok || strings.Contains(spec, ",") {
		return ""
	}
	first, last, ok := strings.Cut(spec, "-")
	if !ok {
		return ""
	}
	switch {
	case first == "" && last != "":
		// Suffix range: bytes=-n.
		if _, err := strconv.ParseUint(last, 10, 64); err != nil {
			return ""
		}
	case first != "":
		start, err := strconv.ParseUint(first, 10, 64)
		if err != nil {
			return ""
		}
		if last != "" {
			end, err := strconv.ParseUint(last, 10, 64)
			if err != nil || end < start {
				return ""
			}
		}
	default:
		return ""
	}
	return value
}

// isPDF reports whether a stored content type is application/pdf, parsed the
// same way isInlineSafe parses it (mime.ParseMediaType, lowercased, ignoring
// parameters) so "application/pdf; charset=binary" still matches. A parse
// error returns false — fail closed, matching isInlineSafe.
func isPDF(contentType string) bool {
	mediaType, _, err := mime.ParseMediaType(contentType)
	if err != nil {
		return false
	}
	return strings.ToLower(mediaType) == "application/pdf"
}

// objectViewCSP builds the Content-Security-Policy for an inline object body.
//
// `sandbox` gives the body an opaque origin with no script execution, so a
// mislabelled body cannot act on the console's origin — that is the property
// worth protecting and it is preserved in every branch below.
//
// PDFs additionally need `allow-scripts`: browsers render PDFs with a viewer
// that is itself scripted, and a fully sandboxed frame blanks it. This is a
// deliberate, narrow relaxation — `allow-same-origin` is NOT granted, so the
// document keeps its opaque origin and still cannot read the console's cookies
// (including the deliberately non-HttpOnly csrf_token), touch the parent DOM,
// or make credentialed same-origin requests. Scripts confined to an opaque
// origin cannot reach anything that matters.
//
// frame-ancestors 'self' lets the console's own viewer frame the body while
// still refusing every other site.
func objectViewCSP(contentType string) string {
	if isPDF(contentType) {
		return "sandbox allow-scripts; frame-ancestors 'self'"
	}
	return "sandbox; frame-ancestors 'self'"
}

// bucketCredCacheKey is where resolveBucket caches what it found for a
// bucket. It is keyed by cluster too: two clusters can each have a bucket of
// the same name, with different keys. The segment is part of the key as the
// caller wrote it, so a bucket opened by alias and by ID has two entries. The
// "key:<clusterID>:" prefix is a contract: admin_clusters.go and ProxyHandler
// drop a whole cluster's entries by it.
func bucketCredCacheKey(clusterID, bucket string) string {
	return fmt.Sprintf("key:%s:%s", clusterID, bucket)
}

// isBucketID reports whether a {bucket} path segment is a Garage bucket ID: 64
// lowercase hex characters. An S3 bucket name is at most 63 characters, so the
// two can never be confused.
func isBucketID(s string) bool {
	if len(s) != 64 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

// fetchBucketInfo reads a bucket from the admin API by the {bucket} path
// segment: by ID when the segment is one, by global alias otherwise. It is the
// only place that turns a segment into a GetBucketInfo call.
func fetchBucketInfo(cluster *utils.Cluster, segment string) (schema.Bucket, error) {
	var info schema.Bucket
	param := "globalAlias="
	if isBucketID(segment) {
		param = "id="
	}
	body, err := cluster.Fetch("/v2/GetBucketInfo?"+param+url.QueryEscape(segment), &utils.FetchOptions{})
	if err != nil {
		return info, err
	}
	if err := json.Unmarshal(body, &info); err != nil {
		return info, err
	}
	return info, nil
}

// keyNeed is what a caller needs the signing key to be allowed to do.
type keyNeed int

const (
	// needReadWrite is for object reads and writes: a key with read and write.
	needReadWrite keyNeed = iota
	// needOwner is for bucket configuration (lifecycle rules, CORS), which
	// Garage answers only for a key with the Owner permission. Read and write
	// are not required.
	needOwner
)

// ownerCacheSuffix is added to bucketCredCacheKey for an owner resolution. A
// '#' cannot occur in a bucket name or ID, so no bucket's read-write key can
// collide with another's owner key, and the "key:<clusterID>:" prefix that
// ProxyHandler evicts by still covers both.
const ownerCacheSuffix = "#owner"

// noUsableKeyError is resolveBucket's answer when the bucket has no key with
// what the caller needs. It is the user's to fix in the Permissions tab, unlike
// an admin API failure, so handlers can tell the two apart.
type noUsableKeyError struct{ msg string }

func (e *noUsableKeyError) Error() string { return e.msg }

// resolveCacheKey is where resolveBucket caches a resolution for need.
func resolveCacheKey(clusterID, segment string, need keyNeed) string {
	key := bucketCredCacheKey(clusterID, segment)
	if need == needOwner {
		key += ownerCacheSuffix
	}
	return key
}

// bucketTarget is what a {bucket} path segment resolves to: credentials for the
// bucket (read-write or owner, by keyNeed), and the name to send to S3 with
// them.
type bucketTarget struct {
	Creds aws.CredentialsProvider
	// Name is the bucket name S3 must see for these credentials: a global
	// alias, or, for a bucket that has none, the chosen key's local alias.
	Name string
}

// resolveBucket turns a {bucket} path segment (a global alias, or a bucket ID)
// into a bucketTarget, cached for an hour under bucketCredCacheKey.
//
// Among the keys that have what need asks for (read and write access, or the
// Owner permission), the first one is used, except that a bucket with no global
// alias needs one that also has a local alias for it (S3 resolves a bucket name
// through the signing key's local aliases). Secrets are fetched for the chosen
// key only.
func resolveBucket(cluster *utils.Cluster, segment string, need keyNeed) (bucketTarget, error) {
	cacheKey := resolveCacheKey(cluster.ID, segment, need)
	if cached := utils.Cache.Get(cacheKey); cached != nil {
		return cached.(bucketTarget), nil
	}

	bucketData, err := fetchBucketInfo(cluster, segment)
	if err != nil {
		return bucketTarget{}, err
	}

	// Addressed by global alias, the segment is already the name S3 wants.
	name := segment
	needLocalAlias := false
	if isBucketID(segment) {
		if len(bucketData.GlobalAliases) > 0 {
			name = bucketData.GlobalAliases[0]
		} else {
			needLocalAlias = true
		}
	}

	var chosen *schema.KeyElement
	for i := range bucketData.Keys {
		k := &bucketData.Keys[i]
		if need == needOwner {
			if !k.Permissions.Owner {
				continue
			}
		} else if !k.Permissions.Read || !k.Permissions.Write {
			continue
		}
		if needLocalAlias {
			if len(k.BucketLocalAliases) == 0 {
				continue
			}
			name = k.BucketLocalAliases[0]
		}
		chosen = k
		break
	}

	var key schema.KeyElement
	if chosen != nil {
		body, err := cluster.Fetch(fmt.Sprintf("/v2/GetKeyInfo?id=%s&showSecretKey=true", url.QueryEscape(chosen.AccessKeyID)), &utils.FetchOptions{})
		if err != nil {
			return bucketTarget{}, err
		}
		if err := json.Unmarshal(body, &key); err != nil {
			return bucketTarget{}, err
		}
	}

	if chosen == nil || key.AccessKeyID == "" || key.SecretAccessKey == "" {
		hint := ""
		if needLocalAlias {
			hint = "; a bucket without a global alias also needs that key to have a local alias for it"
		}
		if need == needOwner {
			return bucketTarget{}, &noUsableKeyError{fmt.Sprintf(
				"no access key with Owner permission is assigned to bucket %q; "+
					"give a key Owner permission in the Permissions tab to manage lifecycle rules and CORS%s",
				segment, hint,
			)}
		}
		return bucketTarget{}, &noUsableKeyError{fmt.Sprintf(
			"no access key with read and write permission is assigned to bucket %q; "+
				"grant a key read and write access to this bucket in the Permissions tab%s",
			segment, hint,
		)}
	}

	target := bucketTarget{
		Creds: credentials.NewStaticCredentialsProvider(key.AccessKeyID, key.SecretAccessKey, ""),
		Name:  name,
	}
	utils.Cache.Set(cacheKey, target, time.Hour)

	return target, nil
}

// refusedCredentials reports whether err means Garage no longer accepts the
// credentials cached for a bucket: any HTTP 403, or a NoSuchBucket answer (the
// alias now names a different bucket, or none). It goes by status because a
// HeadObject 403 has no body and so no error code. A missing object
// (NoSuchKey, 404) says nothing about the credentials.
func refusedCredentials(err error) bool {
	if err == nil {
		return false
	}
	var withStatus interface{ HTTPStatusCode() int }
	if errors.As(err, &withStatus) && withStatus.HTTPStatusCode() == http.StatusForbidden {
		return true
	}
	var apiErr smithy.APIError
	return errors.As(err, &apiErr) && apiErr.ErrorCode() == "NoSuchBucket"
}

// forgetRefusedCredentials returns an S3 client option that drops the cache
// entry cacheKey (the one resolveBucket filled for this client) whenever Garage
// refuses its credentials, so the next request fetches
// a fresh key instead of failing until the entry expires. This covers a key
// that was denied, deleted or expired, or an alias that moved, by any means
// (this console, the garage CLI, another console). It never retries: replaying
// a PUT body is unsafe, and the next request already recovers. The error is
// returned unchanged.
func forgetRefusedCredentials(cacheKey string) func(*s3.Options) {
	return func(o *s3.Options) {
		o.APIOptions = append(o.APIOptions, func(stack *middleware.Stack) error {
			return stack.Deserialize.Add(middleware.DeserializeMiddlewareFunc(
				"ForgetRefusedBucketCredentials",
				func(ctx context.Context, in middleware.DeserializeInput, next middleware.DeserializeHandler) (
					middleware.DeserializeOutput, middleware.Metadata, error,
				) {
					out, md, err := next.HandleDeserialize(ctx, in)
					if refusedCredentials(err) && utils.Cache != nil {
						utils.Cache.Delete(cacheKey)
					}
					return out, md, err
				},
			// Before, not After: the operation's own deserializer is what turns
			// a 403 into an error, so this must wrap it to see that error.
			), middleware.Before)
		})
	}
}

// getS3Client returns an S3 client for the bucket the {bucket} path segment
// names, and the bucket name to send to S3 with it. Handlers must put that
// name in every S3 input, never the segment: the segment stays what URLs, cache
// keys and download tokens use.
func getS3Client(cluster *utils.Cluster, bucket string) (*s3.Client, string, error) {
	return getS3ClientForEndpoint(cluster, bucket, cluster.GetS3Endpoint())
}

// getS3OwnerClient is getS3Client with a key that has the Owner permission, for
// the bucket configuration endpoints (lifecycle, CORS) that Garage answers only
// to an owner. It never falls back to the read-write key.
func getS3OwnerClient(cluster *utils.Cluster, bucket string) (*s3.Client, string, error) {
	return newS3Client(cluster, bucket, cluster.GetS3Endpoint(), needOwner)
}

func getS3ClientForEndpoint(cluster *utils.Cluster, bucket, endpoint string) (*s3.Client, string, error) {
	return newS3Client(cluster, bucket, endpoint, needReadWrite)
}

func newS3Client(cluster *utils.Cluster, bucket, endpoint string, need keyNeed) (*s3.Client, string, error) {
	target, err := resolveBucket(cluster, bucket, need)
	if err != nil {
		return nil, "", fmt.Errorf("cannot get credentials for bucket %s: %w", bucket, err)
	}

	cacheKey := resolveCacheKey(cluster.ID, bucket, need)

	// Determine whether to disable HTTPS
	disableHTTPS := !strings.HasPrefix(endpoint, "https://")

	// AWS config without BaseEndpoint
	awsConfig := aws.Config{
		Credentials: target.Creds,
		Region:      cluster.GetS3Region(),
		// The SDK builds its own transport, so it takes the extra CAs through
		// the TLS config. A nil config is the system default.
		HTTPClient: awshttp.NewBuildableClient().WithTransportOptions(func(tr *http.Transport) {
			tr.TLSClientConfig = utils.OutboundTLSConfig()
		}),
	}

	// Build S3 client with custom endpoint resolver for proper signing
	client := s3.NewFromConfig(awsConfig, func(o *s3.Options) {
		o.UsePathStyle = true
		o.EndpointOptions.DisableHTTPS = disableHTTPS
		o.EndpointResolver = s3.EndpointResolverFunc(func(region string, opts s3.EndpointResolverOptions) (aws.Endpoint, error) {
			return aws.Endpoint{
				URL:           endpoint,
				SigningRegion: cluster.GetS3Region(),
			}, nil
		})
	}, forgetRefusedCredentials(cacheKey))

	return client, target.Name, nil
}
