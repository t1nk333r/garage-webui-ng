package router

import (
	"bytes"
	"context"
	"crypto/md5"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"io"
	"net/http"
	"net/url"
	"path"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/d7eeem/garage-webui-ng/schema"
	"github.com/d7eeem/garage-webui-ng/utils"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
)

// Directory listings for website buckets.
//
// Garage's website endpoint serves only the configured index document; it
// never produces a folder listing, and anonymous visitors cannot call
// ListObjectsV2. So a listing has to exist as real objects: this file writes
// one static index page into every folder of a bucket, and the refresher in
// listing_refresher.go keeps them current.
//
// Safety rule, carried over from plans/063: never overwrite or delete an
// index object this tool did not write. Every generated page carries the
// listingMarkerKey user-metadata entry; every write HEADs its target first and
// every delete re-HEADs it immediately before deleting, and a missing marker
// always means "leave it alone".
//
// Whether listing is enabled is read from the bucket, not stored locally: it
// is on exactly when the root index document exists and carries the marker.

// listingMarkerKey is the S3 user-metadata key (sent as
// x-amz-meta-garage-webui-ng-generated) that marks a page as ours.
const (
	listingMarkerKey     = "garage-webui-ng-generated"
	listingMarkerValue   = "1"
	defaultIndexDocument = "index.html"
)

// Caps on a single sync. They are vars, not consts, only so tests can shrink
// them; production code never assigns to them.
var (
	// The walk reads at most listingWalkMaxPages pages of
	// listingWalkPageSize keys (100,000 keys) before refusing the bucket as
	// too large to list.
	listingWalkPageSize int32 = maxListKeys
	listingWalkMaxPages       = 100

	// At most this many pages are written per run; a later run continues,
	// because unchanged pages do not count against it.
	listingMaxWrites = 5000

	// A page lists at most this many entries and says how many it left out.
	listingMaxRows = 10000

	// HEADs, PUTs and DELETEs run at most this many at a time.
	listingConcurrency = 8

	// listingSyncTimeout bounds one generate, refresh or removal run.
	listingSyncTimeout = 10 * time.Minute

	// listingLockWait is how long a removal waits for a running refresh.
	listingLockWait = 30 * time.Second

	// listingRequestMaxBytes bounds the body of PUT /listing, a theme.
	listingRequestMaxBytes int64 = 8 << 10
)

var (
	errListingConflict = errors.New(
		"this bucket already has an index document that Garage WebUI-NG did not create; " +
			"it will not be replaced or deleted")
	errListingTooLarge = errors.New(
		"this bucket has too many objects for a generated listing")
	errListingNotEnabled = errors.New("directory listing is not enabled for this bucket")
	errListingBusy       = errors.New(
		"a directory listing update is already running for this bucket; try again in a moment")
)

type listingMode int

const (
	// listingCreate writes the root page if it is absent: enabling, or
	// "refresh now".
	listingCreate listingMode = iota
	// listingUpdate only refreshes a bucket whose root page is already ours.
	// Background runs use it, so they can never re-enable a listing that was
	// switched off while they waited.
	listingUpdate
)

// --- per-bucket lock -----------------------------------------------------

// Every generate, refresh and removal for a bucket runs under one lock, keyed
// by bucket ID rather than alias so two aliases of one bucket share it. A
// buffered channel rather than a sync.Mutex because a removal needs to wait
// with a deadline and a handler needs a non-blocking try.
var listingLocks = struct {
	sync.Mutex
	m map[string]chan struct{}
}{m: map[string]chan struct{}{}}

func listingLockFor(bucketID string) chan struct{} {
	listingLocks.Lock()
	defer listingLocks.Unlock()
	l, ok := listingLocks.m[bucketID]
	if !ok {
		l = make(chan struct{}, 1)
		listingLocks.m[bucketID] = l
	}
	return l
}

func tryLockListing(bucketID string) (unlock func(), ok bool) {
	l := listingLockFor(bucketID)
	select {
	case l <- struct{}{}:
		return func() { <-l }, true
	default:
		return nil, false
	}
}

func lockListing(ctx context.Context, bucketID string) (unlock func(), err error) {
	l := listingLockFor(bucketID)
	select {
	case l <- struct{}{}:
		return func() { <-l }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func listingLocked(bucketID string) bool {
	return len(listingLockFor(bucketID)) > 0
}

// --- last-run record ------------------------------------------------------

// listingRecords keeps the outcome of the most recent run per bucket ID, for
// the status line. It is in memory only: after a restart the status simply
// has no last run until the next one.
var listingRecords = struct {
	sync.Mutex
	m map[string]schema.DirectoryListingSync
}{m: map[string]schema.DirectoryListingSync{}}

func recordListingSync(bucketID string, rec schema.DirectoryListingSync) {
	listingRecords.Lock()
	defer listingRecords.Unlock()
	listingRecords.m[bucketID] = rec
}

func forgetListingSync(bucketID string) {
	listingRecords.Lock()
	defer listingRecords.Unlock()
	delete(listingRecords.m, bucketID)
}

func lastListingSync(bucketID string) *schema.DirectoryListingSync {
	listingRecords.Lock()
	defer listingRecords.Unlock()
	rec, ok := listingRecords.m[bucketID]
	if !ok {
		return nil
	}
	return &rec
}

// --- bucket config --------------------------------------------------------

// fetchBucket reads the bucket a {bucket} path segment names: a global alias,
// or a bucket ID.
func fetchBucket(cluster *utils.Cluster, bucket string) (schema.Bucket, error) {
	info, err := fetchBucketInfo(cluster, bucket)
	if err != nil {
		return info, fmt.Errorf("cannot read bucket %q: %w", bucket, err)
	}
	return info, nil
}

// listingIndexDocument returns the index document pages are written as.
// Garage treats an empty indexDocument as "index.html". A name containing a
// slash is refused: a page is written as <folder>/<indexDocument>, and a
// nested name would put it somewhere the website endpoint never looks.
func listingIndexDocument(info schema.Bucket) (string, error) {
	doc := info.WebsiteConfig.IndexDocument
	if doc == "" {
		doc = defaultIndexDocument
	}
	if !validListingSegment(doc) {
		return doc, fmt.Errorf("index document %q must be a plain file name for a directory listing", doc)
	}
	return doc, nil
}

func validListingSegment(s string) bool {
	return s != "" && s != "." && s != ".." && !strings.Contains(s, "/")
}

// --- S3 primitives --------------------------------------------------------

type indexState int

const (
	indexAbsent indexState = iota
	indexGenerated
	indexForeign
)

func isGeneratedListing(meta map[string]string) bool {
	for k, v := range meta {
		if strings.EqualFold(k, listingMarkerKey) && strings.TrimSpace(v) == listingMarkerValue {
			return true
		}
	}
	return false
}

// headIndex reports who owns key. It is the only thing a write or delete
// trusts, and it is re-run immediately before each one.
func headIndex(ctx context.Context, client *s3.Client, s3Bucket, key string) (indexState, error) {
	state, _, err := headIndexMeta(ctx, client, s3Bucket, key)
	return state, err
}

// headIndexMeta is headIndex that also returns the object's user metadata.
func headIndexMeta(ctx context.Context, client *s3.Client, s3Bucket, key string) (indexState, map[string]string, error) {
	out, err := client.HeadObject(ctx, &s3.HeadObjectInput{
		Bucket: aws.String(s3Bucket),
		Key:    aws.String(key),
	})
	if err != nil {
		if isNotFoundErr(err) {
			return indexAbsent, nil, nil
		}
		return indexAbsent, nil, fmt.Errorf("cannot read %q: %w", key, err)
	}
	if isGeneratedListing(out.Metadata) {
		return indexGenerated, out.Metadata, nil
	}
	return indexForeign, out.Metadata, nil
}

// listingPageMeta is the user metadata of a page rendered with theme.
func listingPageMeta(theme schema.DirectoryListingTheme) map[string]string {
	meta := map[string]string{listingMarkerKey: listingMarkerValue}
	if v := encodeListingTheme(theme); v != "" {
		meta[listingThemeKey] = v
	}
	return meta
}

func putListingPage(ctx context.Context, client *s3.Client, s3Bucket, key string, body []byte, meta map[string]string) error {
	_, err := client.PutObject(ctx, &s3.PutObjectInput{
		Bucket:        aws.String(s3Bucket),
		Key:           aws.String(key),
		Body:          bytes.NewReader(body),
		ContentLength: aws.Int64(int64(len(body))),
		ContentType:   aws.String("text/html; charset=utf-8"),
		// Garage stores this and serves it back from the website endpoint,
		// so browsers revalidate instead of showing a stale listing.
		CacheControl: aws.String("no-cache"),
		Metadata:     meta,
	})
	if err != nil {
		return fmt.Errorf("cannot write %q: %w", key, err)
	}
	return nil
}

// deleteListingPage deletes key only if it is still one of ours, judged by a
// HEAD made immediately before the delete.
func deleteListingPage(ctx context.Context, client *s3.Client, s3Bucket, key string) (bool, error) {
	state, err := headIndex(ctx, client, s3Bucket, key)
	if err != nil || state != indexGenerated {
		return false, err
	}
	if _, err := client.DeleteObject(ctx, &s3.DeleteObjectInput{
		Bucket: aws.String(s3Bucket),
		Key:    aws.String(key),
	}); err != nil {
		return false, fmt.Errorf("cannot delete %q: %w", key, err)
	}
	return true, nil
}

type listingObject struct {
	key      string
	size     int64
	modified time.Time
	etag     string // unquoted, lowercase
}

// walkListingObjects lists every key in the bucket, keeping those keep
// accepts (nil keeps all). maxPages <= 0 means no cap; complete is false when
// the cap stopped the walk before the end of the listing.
func walkListingObjects(ctx context.Context, client *s3.Client, s3Bucket string, maxPages int, keep func(string) bool) (objs []listingObject, complete bool, err error) {
	var token *string
	for pages := 0; maxPages <= 0 || pages < maxPages; pages++ {
		out, err := client.ListObjectsV2(ctx, &s3.ListObjectsV2Input{
			Bucket:            aws.String(s3Bucket),
			MaxKeys:           aws.Int32(listingWalkPageSize),
			ContinuationToken: token,
		})
		if err != nil {
			return nil, false, fmt.Errorf("cannot list bucket: %w", err)
		}
		for _, o := range out.Contents {
			key := aws.ToString(o.Key)
			if keep != nil && !keep(key) {
				continue
			}
			obj := listingObject{
				key:  key,
				size: aws.ToInt64(o.Size),
				etag: strings.ToLower(strings.Trim(aws.ToString(o.ETag), `"`)),
			}
			if o.LastModified != nil {
				obj.modified = *o.LastModified
			}
			objs = append(objs, obj)
		}
		if !aws.ToBool(out.IsTruncated) || out.NextContinuationToken == nil {
			return objs, true, nil
		}
		token = out.NextContinuationToken
	}
	return objs, false, nil
}

// runBounded calls fn for each item with at most listingConcurrency running
// at once, and returns when all have finished.
func runBounded[T any](items []T, fn func(T)) {
	sem := make(chan struct{}, listingConcurrency)
	var wg sync.WaitGroup
	for _, item := range items {
		wg.Add(1)
		sem <- struct{}{}
		go func(item T) {
			defer wg.Done()
			defer func() { <-sem }()
			fn(item)
		}(item)
	}
	wg.Wait()
}

// --- folder tree ----------------------------------------------------------

type listingFile struct {
	name     string
	size     int64
	modified time.Time
}

type listingFolder struct {
	prefix  string // "" for the root, otherwise ends in "/"
	folders map[string]bool
	files   []listingFile
	// index is the existing index document object in this folder, if any.
	index *listingObject
	// foreign is set once a HEAD has shown the index is someone else's.
	foreign bool
}

type listingTree struct {
	folders  map[string]*listingFolder
	objects  int
	unlisted int
}

func newListingTree() *listingTree {
	return &listingTree{folders: map[string]*listingFolder{
		"": {prefix: "", folders: map[string]bool{}},
	}}
}

// ensure creates the folder at segs and every folder above it.
func (t *listingTree) ensure(segs []string) *listingFolder {
	cur := t.folders[""]
	prefix := ""
	for _, s := range segs {
		cur.folders[s] = true
		prefix += s + "/"
		next, ok := t.folders[prefix]
		if !ok {
			next = &listingFolder{prefix: prefix, folders: map[string]bool{}}
			t.folders[prefix] = next
		}
		cur = next
	}
	return cur
}

func validListingSegments(segs []string) bool {
	for _, s := range segs {
		if s == "" || s == "." || s == ".." {
			return false
		}
	}
	return true
}

// buildListingTree sorts every key into folders. Keys named indexDoc are not
// listed: they are the pages themselves (ours, or a folder's own page). An
// index document in a folder that holds nothing else is returned in
// indexOnly for the caller to classify, because whether that folder exists
// depends on who wrote the page.
func buildListingTree(objs []listingObject, indexDoc string) (*listingTree, map[string]listingObject) {
	t := newListingTree()
	indexes := map[string]listingObject{}

	for _, o := range objs {
		// The trailing slash is checked before the base name is compared, so a
		// folder marker named "index.html/" is a folder, not an index page.
		marker := strings.HasSuffix(o.key, "/")
		segs := strings.Split(strings.TrimSuffix(o.key, "/"), "/")
		if !validListingSegments(segs) {
			t.unlisted++
			continue
		}
		if marker {
			t.ensure(segs)
			continue
		}
		dir, base := segs[:len(segs)-1], segs[len(segs)-1]
		if base == indexDoc {
			indexes[listingPrefix(dir)] = o
			continue
		}
		f := t.ensure(dir)
		f.files = append(f.files, listingFile{name: base, size: o.size, modified: o.modified})
		t.objects++
	}

	indexOnly := map[string]listingObject{}
	for prefix, o := range indexes {
		if f, ok := t.folders[prefix]; ok {
			o := o
			f.index = &o
		} else {
			indexOnly[prefix] = o
		}
	}
	return t, indexOnly
}

func listingPrefix(segs []string) string {
	if len(segs) == 0 {
		return ""
	}
	return strings.Join(segs, "/") + "/"
}

func listingSegments(prefix string) []string {
	if prefix == "" {
		return nil
	}
	return strings.Split(strings.TrimSuffix(prefix, "/"), "/")
}

// --- rendering ------------------------------------------------------------

type listingCrumb struct {
	Name    string
	Href    string
	Current bool
}

type listingRow struct {
	Name     string
	Href     string
	Dir      bool
	Kind     string
	Size     string
	Bytes    int64
	Unix     int64
	Modified string
	ISO      string
}

type listingPageData struct {
	Theme    string
	ThemeCSS template.CSS
	Bucket   string
	Path     string
	Heading  string
	Crumbs   []listingCrumb
	Parent   bool
	Rows     []listingRow
	Hidden   int
	Stats    []string
	Unlisted string
}

// listingScript sorts the table when a column header is clicked and filters
// its rows by name. Folders stay first; Name starts ascending, Size and Last
// modified start with the largest and newest. Name order is the server's own
// byte order, so sorting by name is the original row order or its reverse.
// The filter box ships hidden and appears only when the folder holds enough
// rows to need it; "/" focuses it and Escape clears it. Without the script the
// headers stay plain text, the box stays hidden and the table keeps that
// order.
//
// It is the page's only script, and the CSP admits exactly these bytes by
// hash, so a file name that somehow escaped into the markup still could not
// run. It must hold no comments: html/template strips them, which would break
// the hash — TestListingPageScriptMatchesItsHash fails if it does.
const listingScript = `(function () {
  var body = document.getElementById("entries");
  if (!body || body.rows.length < 2) return;
  var rows = Array.prototype.map.call(body.rows, function (row, i) {
    return {
      row: row,
      i: i,
      name: row.cells[0].textContent.toLowerCase(),
      dir: !row.hasAttribute("data-size"),
      size: Number(row.getAttribute("data-size")),
      time: Number(row.getAttribute("data-time"))
    };
  });
  var heads = document.querySelectorAll("th[data-sort]");
  var key = "name";
  var desc = false;
  function sort() {
    rows.sort(function (a, b) {
      if (a.dir !== b.dir) return a.dir ? -1 : 1;
      var d = key === "name" ? a.i - b.i : a.dir ? 0 : a[key] - b[key];
      return (desc ? -d : d) || a.i - b.i;
    });
    var frag = document.createDocumentFragment();
    rows.forEach(function (r) { frag.appendChild(r.row); });
    body.appendChild(frag);
    Array.prototype.forEach.call(heads, function (th) {
      if (th.getAttribute("data-sort") === key) {
        th.setAttribute("aria-sort", desc ? "descending" : "ascending");
      } else {
        th.removeAttribute("aria-sort");
      }
    });
  }
  Array.prototype.forEach.call(heads, function (th) {
    var button = document.createElement("button");
    button.type = "button";
    button.textContent = th.textContent;
    th.textContent = "";
    th.appendChild(button);
    button.addEventListener("click", function () {
      var k = th.getAttribute("data-sort");
      desc = k === key ? !desc : k !== "name";
      key = k;
      sort();
    });
  });
  var bar = document.getElementById("bar");
  var input = document.getElementById("filter");
  var none = document.getElementById("none");
  if (!bar || !input || rows.length < 8) return;
  bar.hidden = false;
  function filter() {
    var q = input.value.trim().toLowerCase();
    var shown = 0;
    rows.forEach(function (r) {
      var hit = !q || r.name.indexOf(q) !== -1;
      r.row.hidden = !hit;
      if (hit) shown++;
    });
    if (none) none.hidden = shown > 0;
  }
  input.addEventListener("input", filter);
  document.addEventListener("keydown", function (e) {
    if (e.key === "/" && document.activeElement !== input && !e.ctrlKey && !e.metaKey && !e.altKey) {
      e.preventDefault();
      input.focus();
    } else if (e.key === "Escape" && document.activeElement === input) {
      input.value = "";
      filter();
    }
  });
  filter();
})();
`

// listingScriptHash is the CSP source for listingScript.
var listingScriptHash = func() string {
	sum := sha256.Sum256([]byte(listingScript))
	return "'sha256-" + base64.StdEncoding.EncodeToString(sum[:]) + "'"
}()

// listingPageTemplate is self-contained: inline CSS, listingScript and
// nothing else, no external fetch, and a meta CSP that forbids anything
// more. Every link is relative, so the page works whatever host or path the
// site is served under. Colors come from listingThemeCSS, and every other
// shade is mixed from those variables, so a web UI theme carries through.
// Rules are mixed from the text color, not taken from --line: several dark
// daisyUI themes (night, dracula, dark) make base-300 darker than base-100,
// which left the lines all but invisible. Fonts are the visitor's own (Inter when installed, else the system
// face), since the CSP admits no font fetch. The icons are lucide's, as in the
// web UI, drawn from an inline sprite because the CSP admits no image fetch.
// The sort arrow and the breadcrumb separator are declared twice: the second
// gives them empty alt text, since aria-sort and the list already say it, and
// the first is the fallback for browsers that cannot parse that.
var listingPageTemplate = template.Must(template.New("listing").Parse(`<!DOCTYPE html>
<html lang="en"{{with .Theme}} data-theme="{{.}}"{{end}}>
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<meta http-equiv="Content-Security-Policy" content="default-src 'none'; style-src 'unsafe-inline'; script-src ` + listingScriptHash + `; base-uri 'none'; form-action 'none'">
<meta name="generator" content="Garage WebUI-NG">
<title>Index of {{.Path}} · {{.Bucket}}</title>
<style>
{{.ThemeCSS}}
:root{--rule:color-mix(in oklab,var(--fg) 13%,var(--bg));--soft:color-mix(in oklab,var(--fg) 4%,var(--bg));--ring:color-mix(in oklab,var(--accent) 45%,transparent);--ease:cubic-bezier(.2,.8,.2,1)}
*,*::before,*::after{box-sizing:border-box}
html{-webkit-text-size-adjust:100%;text-size-adjust:100%}
body{margin:0;background:var(--bg);color:var(--fg);font:15px/1.5 "Inter Variable",Inter,ui-sans-serif,system-ui,-apple-system,"Segoe UI",Roboto,sans-serif;-webkit-font-smoothing:antialiased}
a{color:inherit;text-decoration:none}
a:focus-visible,button:focus-visible,input:focus-visible{outline:2px solid var(--ring);outline-offset:2px;border-radius:6px}
.wrap{width:100%;max-width:1080px;margin:0 auto;padding:0 32px}
.sprite{position:absolute;width:0;height:0;overflow:hidden}
.i{width:18px;height:18px;flex:none;fill:none;stroke:currentColor;stroke-width:1.75;stroke-linecap:round;stroke-linejoin:round}
.top{padding-top:56px;padding-bottom:28px}
.site{display:flex;align-items:center;gap:8px;margin:0 0 12px;font-size:13px;font-weight:500;color:var(--muted)}
.site .i{width:16px;height:16px;color:var(--accent)}
h1{margin:0;font-size:clamp(28px,4.2vw,40px);line-height:1.1;font-weight:650;letter-spacing:-.022em;overflow-wrap:anywhere}
.crumbs ol{display:flex;flex-wrap:wrap;align-items:center;margin:14px 0 0;padding:0;list-style:none;font-size:14px;color:var(--muted)}
.crumbs li{display:flex;align-items:center;min-width:0}
.crumbs li+li::before{content:"/";content:"/"/"";margin:0 8px;opacity:.55}
.crumbs a{overflow-wrap:anywhere;border-radius:6px;transition:color .15s var(--ease)}
.crumbs a:hover{color:var(--fg)}
.crumbs a[aria-current]{color:var(--fg);font-weight:550}
.stats{display:flex;flex-wrap:wrap;gap:8px;margin:20px 0 0;padding:0;list-style:none}
.stats li{padding:3px 11px;border:1px solid var(--rule);border-radius:999px;font-size:13px;color:var(--muted);white-space:nowrap}
.bar{display:flex;align-items:center;gap:10px;height:44px;margin:0 0 14px;padding:0 14px;max-width:360px;border:1px solid var(--rule);border-radius:12px;background:var(--soft);color:var(--muted);transition:border-color .15s var(--ease),box-shadow .15s var(--ease)}
.bar[hidden]{display:none}
.bar:focus-within{border-color:color-mix(in oklab,var(--accent) 60%,var(--rule));box-shadow:0 0 0 3px var(--ring)}
.bar input{flex:1;min-width:0;height:100%;border:0;background:none;color:var(--fg);font:inherit;outline:none}
.bar input::placeholder{color:var(--muted);opacity:1}
.bar input::-webkit-search-cancel-button{display:none}
kbd{padding:1px 7px;border:1px solid var(--rule);border-radius:6px;font:12px/1.5 ui-monospace,SFMono-Regular,Menlo,monospace;color:var(--muted)}
.card{border:1px solid var(--rule);border-radius:14px;overflow:hidden}
table{width:100%;border-collapse:collapse}
th{padding:10px 16px;background:var(--soft);border-bottom:1px solid var(--rule);text-align:left;font-size:12px;font-weight:600;letter-spacing:.04em;text-transform:uppercase;color:var(--muted);white-space:nowrap}
th button{font:inherit;color:inherit;letter-spacing:inherit;text-transform:inherit;background:none;border:0;padding:0;cursor:pointer;transition:color .15s var(--ease)}
th button:hover{color:var(--fg)}
th[aria-sort=ascending] button::after{content:" \2191";content:" \2191"/""}
th[aria-sort=descending] button::after{content:" \2193";content:" \2193"/""}
td{padding:0 16px;border-top:1px solid var(--rule);vertical-align:middle}
tbody:first-of-type tr:first-child td{border-top:0}
tbody tr{transition:background-color .15s var(--ease)}
tbody tr:hover{background:var(--soft)}
td.n a{display:flex;align-items:center;gap:12px;min-height:52px;padding:8px 0;font-weight:500}
.ic{display:grid;place-items:center;flex:none;width:34px;height:34px;border-radius:10px;color:var(--k);background:color-mix(in oklab,var(--k) 13%,transparent);transition:transform .2s var(--ease)}
td.n a:hover .ic{transform:translateY(-1px)}
.nm{overflow-wrap:anywhere;background:linear-gradient(currentColor,currentColor) 0 100%/0 1px no-repeat;transition:background-size .25s var(--ease)}
td.n a:hover .nm{background-size:100% 1px}
.sl{color:var(--muted);font-weight:400}
.k-dir{--k:var(--accent)}
.k-up,.k-file,.k-text{--k:var(--muted)}
.k-code{--k:color-mix(in oklab,oklch(68% .12 200) 65%,var(--fg))}
.k-image{--k:color-mix(in oklab,oklch(68% .14 150) 65%,var(--fg))}
.k-video{--k:color-mix(in oklab,oklch(66% .16 15) 65%,var(--fg))}
.k-audio{--k:color-mix(in oklab,oklch(74% .14 75) 65%,var(--fg))}
.k-archive{--k:color-mix(in oklab,oklch(70% .14 50) 65%,var(--fg))}
.s,.d{width:1%;white-space:nowrap}
td.s,td.d{color:var(--muted);font-size:14px}
.s{text-align:right;font-variant-numeric:tabular-nums}
.empty{margin:0;padding:28px 16px;text-align:center;color:var(--muted)}
.empty[hidden]{display:none}
.note{margin:14px 0 0;font-size:14px;color:var(--muted)}
footer.wrap{display:flex;flex-wrap:wrap;justify-content:space-between;gap:6px 24px;padding-top:24px;padding-bottom:48px;font-size:13px;color:var(--muted)}
@media (max-width:640px){
.wrap{padding:0 16px}
.top{padding-top:36px;padding-bottom:22px}
.bar{max-width:none}
thead{display:block}
thead tr{display:flex;gap:6px 18px;padding:10px 16px;background:var(--soft);border-bottom:1px solid var(--rule)}
thead th{padding:0;background:none;border:0}
table,tbody{display:block}
tbody tr{display:flex;flex-wrap:wrap;align-items:baseline;column-gap:8px;padding:0 16px 10px 62px;border-top:1px solid var(--rule)}
tbody:first-of-type tr:first-child{border-top:0}
td{padding:0;border:0}
td.n{flex:0 0 calc(100% + 46px);margin-left:-46px}
td.n a{min-height:48px;padding:10px 0 0;align-items:flex-start}
td.n .nm{padding-top:6px}
.s,.d{width:auto;text-align:left}
td.s,td.d{font-size:13px}
td.d::before{content:"·";content:"·"/"";margin-right:8px}
tr:not([data-size]) td.d,.up td.s{display:none}
.up{padding-bottom:4px}
}
@media (prefers-reduced-motion:reduce){*,*::before,*::after{transition:none!important}}
</style>
</head>
<body>
<svg class="sprite" aria-hidden="true"><symbol id="i-dir" viewBox="0 0 24 24"><path d="M20 20a2 2 0 0 0 2-2V8a2 2 0 0 0-2-2h-7.9a2 2 0 0 1-1.69-.9L9.6 3.9A2 2 0 0 0 7.93 3H4a2 2 0 0 0-2 2v13a2 2 0 0 0 2 2Z"/></symbol><symbol id="i-file" viewBox="0 0 24 24"><path d="M15 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V7Z"/><path d="M14 2v4a2 2 0 0 0 2 2h4"/></symbol><symbol id="i-text" viewBox="0 0 24 24"><path d="M15 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V7Z"/><path d="M14 2v4a2 2 0 0 0 2 2h4"/><path d="M10 9H8"/><path d="M16 13H8"/><path d="M16 17H8"/></symbol><symbol id="i-code" viewBox="0 0 24 24"><path d="M15 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V7Z"/><path d="M14 2v4a2 2 0 0 0 2 2h4"/><path d="m10 13-2 2 2 2"/><path d="m14 17 2-2-2-2"/></symbol><symbol id="i-image" viewBox="0 0 24 24"><rect width="18" height="18" x="3" y="3" rx="2" ry="2"/><circle cx="9" cy="9" r="2"/><path d="m21 15-3.086-3.086a2 2 0 0 0-2.828 0L6 21"/></symbol><symbol id="i-video" viewBox="0 0 24 24"><rect width="18" height="18" x="3" y="3" rx="2"/><path d="M7 3v18"/><path d="M3 7.5h4"/><path d="M3 12h18"/><path d="M3 16.5h4"/><path d="M17 3v18"/><path d="M17 7.5h4"/><path d="M17 16.5h4"/></symbol><symbol id="i-audio" viewBox="0 0 24 24"><path d="M9 18V5l12-2v13"/><circle cx="6" cy="18" r="3"/><circle cx="18" cy="16" r="3"/></symbol><symbol id="i-archive" viewBox="0 0 24 24"><rect width="20" height="5" x="2" y="3" rx="1"/><path d="M4 8v11a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V8"/><path d="M10 12h4"/></symbol><symbol id="i-up" viewBox="0 0 24 24"><path d="M14 9 9 4 4 9"/><path d="M20 20h-7a4 4 0 0 1-4-4V4"/></symbol><symbol id="i-site" viewBox="0 0 24 24"><circle cx="12" cy="12" r="10"/><path d="M12 2a14.5 14.5 0 0 0 0 20 14.5 14.5 0 0 0 0-20"/><path d="M2 12h20"/></symbol><symbol id="i-search" viewBox="0 0 24 24"><circle cx="11" cy="11" r="8"/><path d="m21 21-4.3-4.3"/></symbol></svg>
<header class="top wrap">
<p class="site"><svg class="i" aria-hidden="true"><use href="#i-site"/></svg>Index of {{.Bucket}}</p>
<h1>{{.Heading}}</h1>
{{- if .Parent}}
<nav class="crumbs" aria-label="Folder path"><ol>{{range .Crumbs}}<li><a href="{{.Href}}"{{if .Current}} aria-current="page"{{end}}>{{.Name}}</a></li>{{end}}</ol></nav>
{{- end}}
{{- with .Stats}}
<ul class="stats">{{range .}}<li>{{.}}</li>{{end}}</ul>
{{- end}}
</header>
<main class="wrap">
<div class="bar" id="bar" hidden><svg class="i" aria-hidden="true"><use href="#i-search"/></svg><input id="filter" type="search" placeholder="Filter by name" aria-label="Filter by name" autocomplete="off" spellcheck="false"><kbd aria-hidden="true">/</kbd></div>
<div class="card">
<table>
<thead><tr><th scope="col" data-sort="name" aria-sort="ascending">Name</th><th scope="col" class="s" data-sort="size">Size</th><th scope="col" class="d" data-sort="time">Modified (UTC)</th></tr></thead>
{{- if .Parent}}
<tbody>
<tr class="up"><td class="n"><a href="../"><span class="ic k-up"><svg class="i" aria-hidden="true"><use href="#i-up"/></svg></span><span class="nm">Parent folder</span></a></td><td class="s"></td><td class="d"></td></tr>
</tbody>
{{- end}}
<tbody id="entries">
{{- range .Rows}}
{{- if .Dir}}
<tr><td class="n"><a href="{{.Href}}"><span class="ic k-dir"><svg class="i" aria-hidden="true"><use href="#i-dir"/></svg></span><span class="nm">{{.Name}}<span class="sl">/</span></span></a></td><td class="s">{{.Size}}</td><td class="d"></td></tr>
{{- else}}
<tr data-size="{{.Bytes}}" data-time="{{.Unix}}"><td class="n"><a href="{{.Href}}"><span class="ic k-{{.Kind}}"><svg class="i" aria-hidden="true"><use href="#i-{{.Kind}}"/></svg></span><span class="nm">{{.Name}}</span></a></td><td class="s" title="{{.Bytes}} bytes">{{.Size}}</td><td class="d"><time datetime="{{.ISO}}">{{.Modified}}</time></td></tr>
{{- end}}
{{- end}}
</tbody>
</table>
{{- if not .Rows}}
<p class="empty">This folder is empty.</p>
{{- end}}
<p class="empty" id="none" hidden>No names in this folder match the filter.</p>
</div>
{{- if .Hidden}}
<p class="note">{{.Hidden}} more entries are not shown.</p>
{{- end}}
</main>
<footer class="wrap">{{with .Unlisted}}<span>{{.}}</span>{{end}}<span>Generated by Garage WebUI-NG</span></footer>
<script>` + listingScript + `</script>
</body>
</html>
`))

// listingKinds maps a lower-cased file extension to the icon a row shows.
// Anything not here is a plain file.
var listingKinds = func() map[string]string {
	m := map[string]string{}
	for kind, exts := range map[string]string{
		"image":   ".png .jpg .jpeg .gif .webp .avif .svg .bmp .ico .heic .heif .tif .tiff",
		"video":   ".mp4 .m4v .mkv .mov .webm .avi .mpg .mpeg",
		"audio":   ".mp3 .m4a .aac .flac .wav .ogg .oga .opus",
		"archive": ".zip .tar .gz .tgz .bz2 .xz .zst .7z .rar .deb .rpm .apk .iso .dmg",
		"code":    ".go .js .mjs .ts .tsx .jsx .py .rs .c .h .cc .cpp .java .kt .rb .php .lua .sh .sql .html .htm .css .json .yaml .yml .toml .xml .ini .conf",
		"text":    ".txt .md .rst .pdf .doc .docx .odt .rtf .csv .tsv .log .epub",
	} {
		for _, ext := range strings.Fields(exts) {
			m[ext] = kind
		}
	}
	return m
}()

func listingKind(name string) string {
	if k, ok := listingKinds[strings.ToLower(path.Ext(name))]; ok {
		return k
	}
	return "file"
}

// renderListingPage renders a folder's page. It is deterministic: the same
// folder contents always give the same bytes, which is what lets a sync skip
// a page whose stored ETag (Garage uses the body's MD5) already matches. So
// nothing here may depend on the current time; the header quotes the newest
// file's own timestamp instead. tree, when given, supplies each subfolder's
// item count; a folder whose count is unknown shows none.
func renderListingPage(bucket string, tree *listingTree, f *listingFolder, unlisted int, theme schema.DirectoryListingTheme) ([]byte, error) {
	segs := listingSegments(f.prefix)
	depth := len(segs)

	data := listingPageData{
		Theme:    theme.Name,
		ThemeCSS: listingThemeCSS(theme),
		Bucket:   bucket,
		Path:     "/" + f.prefix,
		Heading:  bucket,
		Parent:   depth > 0,
		Crumbs:   []listingCrumb{{Name: bucket, Href: listingUp(depth), Current: depth == 0}},
	}
	for i, s := range segs {
		data.Crumbs = append(data.Crumbs, listingCrumb{Name: s, Href: listingUp(depth - i - 1), Current: i == depth-1})
	}
	if depth > 0 {
		data.Heading = segs[depth-1]
	}

	folders := make([]string, 0, len(f.folders))
	for name := range f.folders {
		folders = append(folders, name)
	}
	sort.Strings(folders)
	files := append([]listingFile(nil), f.files...)
	sort.Slice(files, func(i, j int) bool { return files[i].name < files[j].name })

	var newest time.Time
	var total int64
	for _, name := range folders {
		// "./" keeps a name such as "note:1" from being read as a URL scheme.
		row := listingRow{Name: name, Href: "./" + url.PathEscape(name) + "/", Dir: true, Kind: "dir"}
		if tree != nil {
			if sub, ok := tree.folders[f.prefix+name+"/"]; ok {
				row.Size = plural(len(sub.folders)+len(sub.files), "item")
			}
		}
		data.Rows = append(data.Rows, row)
	}
	for _, file := range files {
		data.Rows = append(data.Rows, listingRow{
			Name:     file.name,
			Href:     "./" + url.PathEscape(file.name),
			Kind:     listingKind(file.name),
			Size:     humanListingSize(file.size),
			Bytes:    file.size,
			Unix:     file.modified.Unix(),
			Modified: file.modified.UTC().Format("2006-01-02 15:04"),
			ISO:      file.modified.UTC().Format(time.RFC3339),
		})
		total += file.size
		if file.modified.After(newest) {
			newest = file.modified
		}
	}
	if len(data.Rows) > listingMaxRows {
		data.Hidden = len(data.Rows) - listingMaxRows
		data.Rows = data.Rows[:listingMaxRows]
	}

	if len(folders) > 0 {
		data.Stats = append(data.Stats, plural(len(folders), "folder"))
	}
	if len(files) > 0 {
		data.Stats = append(data.Stats, plural(len(files), "file"), humanListingSize(total))
	}
	if !newest.IsZero() {
		data.Stats = append(data.Stats, "Newest file "+newest.UTC().Format("2006-01-02 15:04")+" UTC")
	}
	if unlisted > 0 {
		data.Unlisted = plural(unlisted, "object") + " not listed because the name cannot be linked"
	}

	var buf bytes.Buffer
	if err := listingPageTemplate.Execute(&buf, data); err != nil {
		return nil, fmt.Errorf("cannot render listing page: %w", err)
	}
	return buf.Bytes(), nil
}

func listingUp(levels int) string {
	if levels <= 0 {
		return "./"
	}
	return strings.Repeat("../", levels)
}

func plural(n int, word string) string {
	if n == 1 {
		return "1 " + word
	}
	return fmt.Sprintf("%d %ss", n, word)
}

func humanListingSize(n int64) string {
	if n < 1024 {
		return fmt.Sprintf("%d B", n)
	}
	units := []string{"KiB", "MiB", "GiB", "TiB", "PiB", "EiB"}
	v := float64(n)
	i := -1
	for v >= 1024 && i < len(units)-1 {
		v /= 1024
		i++
	}
	return fmt.Sprintf("%.1f %s", v, units[i])
}

func md5Hex(b []byte) string {
	sum := md5.Sum(b)
	return hex.EncodeToString(sum[:])
}

// --- sync -----------------------------------------------------------------

type listingResult struct {
	folders, objects, written, unchanged, deleted, userPages, unlisted int
	partial                                                            bool
}

func (r listingResult) record(err error) schema.DirectoryListingSync {
	rec := schema.DirectoryListingSync{
		At:        time.Now().UTC(),
		Folders:   r.folders,
		Objects:   r.objects,
		Written:   r.written,
		Unchanged: r.unchanged,
		Deleted:   r.deleted,
		UserPages: r.userPages,
		Unlisted:  r.unlisted,
		Partial:   r.partial,
	}
	if err != nil {
		rec.Error = err.Error()
	}
	return rec
}

// firstError keeps the first error reported by any of a run's workers.
type firstError struct {
	mu  sync.Mutex
	err error
	n   int
}

func (e *firstError) add(err error) {
	if err == nil {
		return
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.err == nil {
		e.err = err
	}
	e.n++
}

func (e *firstError) get() error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.n > 1 {
		return fmt.Errorf("%w (and %d more errors)", e.err, e.n-1)
	}
	return e.err
}

// syncListing brings every folder page of bucket up to date. The caller must
// hold the bucket's listing lock.
//
// The root is checked first, under that lock: in listingUpdate mode an absent
// or foreign root means listing is off and nothing is written, and in
// listingCreate mode a foreign root is a conflict. The root page is then
// written before any other, so a run that fails halfway still leaves the
// listing enabled and the next refresh finishes it.
//
// theme, already normalized, replaces the pages' theme; nil keeps the one
// the root page carries, which is how a refresh preserves it.
func syncListing(ctx context.Context, client *s3.Client, s3Bucket, indexDoc string, mode listingMode, theme *schema.DirectoryListingTheme) (listingResult, error) {
	var res listingResult

	rootState, rootMeta, err := headIndexMeta(ctx, client, s3Bucket, indexDoc)
	if err != nil {
		return res, err
	}
	switch {
	case rootState == indexForeign && mode == listingCreate:
		return res, errListingConflict
	case rootState != indexGenerated && mode == listingUpdate:
		return res, errListingNotEnabled
	}

	objs, complete, err := walkListingObjects(ctx, client, s3Bucket, listingWalkMaxPages, nil)
	if err != nil {
		return res, err
	}
	if !complete {
		return res, fmt.Errorf("%w (more than %d)", errListingTooLarge, int(listingWalkPageSize)*listingWalkMaxPages)
	}

	pageTheme := listingThemeFromMeta(rootMeta)
	if theme != nil {
		pageTheme = *theme
	}
	pageMeta := listingPageMeta(pageTheme)

	tree, indexOnly := buildListingTree(objs, indexDoc)
	res.objects, res.unlisted = tree.objects, tree.unlisted
	errs := &firstError{}

	// A folder that holds nothing but an index page exists only if that page
	// is someone else's; one of ours there is stale, left behind when the
	// folder emptied. Apply every foreign page before judging the stale ones,
	// because a foreign page deeper down keeps its parent folders alive.
	type classified struct {
		prefix string
		obj    listingObject
		state  indexState
	}
	results := make([]*classified, 0, len(indexOnly))
	for p, o := range indexOnly {
		results = append(results, &classified{prefix: p, obj: o})
	}
	sort.Slice(results, func(i, j int) bool { return results[i].prefix < results[j].prefix })
	// A HEAD that fails leaves the page absent from both sets below: it is
	// neither listed nor deleted this run.
	runBounded(results, func(c *classified) {
		var err error
		c.state, err = headIndex(ctx, client, s3Bucket, c.prefix+indexDoc)
		errs.add(err)
	})
	for _, c := range results {
		if c.state == indexForeign {
			f := tree.ensure(listingSegments(c.prefix))
			o := c.obj
			f.index, f.foreign = &o, true
		}
	}
	var stale []string
	for _, c := range results {
		if c.state != indexGenerated {
			continue
		}
		if f, ok := tree.folders[c.prefix]; ok {
			o := c.obj
			f.index = &o
		} else {
			stale = append(stale, c.prefix+indexDoc)
		}
	}
	res.folders = len(tree.folders)

	var written, unchanged, userPages, deleted atomic.Int64
	var partial atomic.Bool
	writePage := func(f *listingFolder) (wrote bool, err error) {
		if f.foreign {
			userPages.Add(1)
			return false, nil
		}
		unlisted := 0
		if f.prefix == "" {
			unlisted = tree.unlisted
		}
		body, err := renderListingPage(s3Bucket, tree, f, unlisted, pageTheme)
		if err != nil {
			return false, err
		}
		if f.index != nil && f.index.etag == md5Hex(body) {
			unchanged.Add(1)
			return false, nil
		}
		if written.Add(1) > int64(listingMaxWrites) {
			written.Add(-1)
			partial.Store(true)
			return false, nil
		}
		key := f.prefix + indexDoc
		state, err := headIndex(ctx, client, s3Bucket, key)
		if err != nil {
			written.Add(-1)
			return false, err
		}
		if state == indexForeign {
			written.Add(-1)
			userPages.Add(1)
			return false, nil
		}
		if err := putListingPage(ctx, client, s3Bucket, key, body, pageMeta); err != nil {
			written.Add(-1)
			return false, err
		}
		return true, nil
	}

	// The root first, alone.
	root := tree.folders[""]
	if _, err := writePage(root); err != nil {
		return res, err
	}
	if root.foreign || userPages.Load() > 0 {
		// Someone put their own root page in place while this run was
		// walking the bucket. Leave every other folder alone too.
		return res, errListingConflict
	}

	rest := make([]*listingFolder, 0, len(tree.folders)-1)
	for prefix, f := range tree.folders {
		if prefix != "" {
			rest = append(rest, f)
		}
	}
	sort.Slice(rest, func(i, j int) bool { return rest[i].prefix < rest[j].prefix })
	runBounded(rest, func(f *listingFolder) {
		if ctx.Err() != nil {
			errs.add(ctx.Err())
			return
		}
		_, err := writePage(f)
		errs.add(err)
	})

	runBounded(stale, func(key string) {
		ok, err := deleteListingPage(ctx, client, s3Bucket, key)
		errs.add(err)
		if ok {
			deleted.Add(1)
		}
	})

	res.written = int(written.Load())
	res.unchanged = int(unchanged.Load())
	res.userPages = int(userPages.Load())
	res.deleted = int(deleted.Load())
	res.partial = partial.Load()
	return res, errs.get()
}

// removeListing deletes every generated page in the bucket, root first, so a
// removal interrupted halfway already reads as disabled and the background
// refresher (which never creates a root page) cannot bring it back. Pages
// someone else wrote are left alone. It works whatever state the root is in,
// which is how stray pages are cleaned up after a conflict, and it never
// touches the bucket's website configuration. The caller must hold the
// bucket's listing lock.
func removeListing(ctx context.Context, client *s3.Client, s3Bucket, indexDoc string) (int, error) {
	deleted := 0
	ok, err := deleteListingPage(ctx, client, s3Bucket, indexDoc)
	if err != nil {
		return 0, err
	}
	if ok {
		deleted++
	}

	suffix := "/" + indexDoc
	objs, _, err := walkListingObjects(ctx, client, s3Bucket, 0, func(key string) bool {
		return strings.HasSuffix(key, suffix)
	})
	if err != nil {
		return deleted, err
	}

	var n atomic.Int64
	errs := &firstError{}
	runBounded(objs, func(o listingObject) {
		ok, err := deleteListingPage(ctx, client, s3Bucket, o.key)
		errs.add(err)
		if ok {
			n.Add(1)
		}
	})
	return deleted + int(n.Load()), errs.get()
}

// --- handlers -------------------------------------------------------------

type Listing struct{}

// GET /listing/{bucket} — whether directory listing is on, and how the last
// run went. A read: it HEADs one object and changes nothing, so a viewer may
// call it.
func (l *Listing) GetStatus(w http.ResponseWriter, r *http.Request) {
	bucket := r.PathValue("bucket")
	info, err := fetchBucket(utils.ClusterFrom(r.Context()), bucket)
	if err != nil {
		utils.ResponseError(w, err)
		return
	}

	status := schema.DirectoryListingStatus{
		WebsiteAccess: info.WebsiteAccess,
		IndexDocument: info.WebsiteConfig.IndexDocument,
		Pending:       listingLocked(info.ID) || listingPending(utils.ClusterFrom(r.Context()), bucket),
		LastSync:      lastListingSync(info.ID),
	}
	if status.IndexDocument == "" {
		status.IndexDocument = defaultIndexDocument
	}

	indexDoc, err := listingIndexDocument(info)
	if err != nil {
		status.Reason = err.Error()
		utils.ResponseSuccess(w, status)
		return
	}
	client, s3Bucket, err := getS3Client(utils.ClusterFrom(r.Context()), bucket)
	if err != nil {
		status.Reason = err.Error()
		utils.ResponseSuccess(w, status)
		return
	}
	state, meta, err := headIndexMeta(r.Context(), client, s3Bucket, indexDoc)
	if err != nil {
		utils.ResponseError(w, err)
		return
	}

	status.Available = true
	status.Enabled = state == indexGenerated
	status.Conflict = state == indexForeign
	if status.Enabled {
		status.Theme = listingThemeFromMeta(meta).Name
	}
	utils.ResponseSuccess(w, status)
}

// PUT /listing/{bucket} — generate the pages now: enables listing, or
// refreshes it if it is already on. An optional body sets the pages' theme
// (schema.DirectoryListingRequest); without one they keep theirs.
func (l *Listing) Enable(w http.ResponseWriter, r *http.Request) {
	bucket := r.PathValue("bucket")
	var req schema.DirectoryListingRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, listingRequestMaxBytes)).Decode(&req); err != nil && !errors.Is(err, io.EOF) {
		utils.ResponseErrorStatus(w, errors.New("invalid request body"), http.StatusBadRequest)
		return
	}
	var theme *schema.DirectoryListingTheme
	if req.Theme != nil {
		t, err := normalizeListingTheme(*req.Theme)
		if err != nil {
			utils.ResponseErrorStatus(w, err, http.StatusBadRequest)
			return
		}
		theme = &t
	}

	info, err := fetchBucket(utils.ClusterFrom(r.Context()), bucket)
	if err != nil {
		utils.ResponseError(w, err)
		return
	}
	// Listings exist to be served by Garage's website endpoint, which resolves
	// only global aliases. A bucket opened by ID that has none can be browsed
	// but not given listings.
	if len(info.GlobalAliases) == 0 {
		utils.ResponseErrorStatus(w, errors.New("directory listings need a global alias; add one in the Overview tab"), http.StatusBadRequest)
		return
	}
	if !info.WebsiteAccess {
		utils.ResponseErrorStatus(w, errors.New("turn on website access for this bucket first"), http.StatusBadRequest)
		return
	}
	indexDoc, err := listingIndexDocument(info)
	if err != nil {
		utils.ResponseErrorStatus(w, err, http.StatusBadRequest)
		return
	}
	client, s3Bucket, err := getS3Client(utils.ClusterFrom(r.Context()), bucket)
	if err != nil {
		utils.ResponseError(w, err)
		return
	}

	unlock, ok := tryLockListing(info.ID)
	if !ok {
		utils.ResponseErrorStatus(w, errListingBusy, http.StatusConflict)
		return
	}
	defer unlock()

	// Detached from the request: a browser navigating away must not leave the
	// bucket half-generated.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), listingSyncTimeout)
	defer cancel()

	res, err := syncListing(ctx, client, s3Bucket, indexDoc, listingCreate, theme)
	if errors.Is(err, errListingConflict) {
		utils.ResponseErrorStatus(w, err, http.StatusConflict)
		return
	}
	rec := res.record(err)
	recordListingSync(info.ID, rec)
	if errors.Is(err, errListingTooLarge) {
		utils.ResponseErrorStatus(w, err, http.StatusUnprocessableEntity)
		return
	}
	if err != nil {
		utils.ResponseError(w, err)
		return
	}
	utils.ResponseSuccess(w, rec)
}

// DELETE /listing/{bucket} — remove every generated page. Website access and
// the bucket's website configuration are left exactly as they are, so every
// direct object URL keeps working; only folder URLs stop resolving.
func (l *Listing) Disable(w http.ResponseWriter, r *http.Request) {
	bucket := r.PathValue("bucket")
	info, err := fetchBucket(utils.ClusterFrom(r.Context()), bucket)
	if err != nil {
		utils.ResponseError(w, err)
		return
	}
	indexDoc, err := listingIndexDocument(info)
	if err != nil {
		utils.ResponseErrorStatus(w, err, http.StatusBadRequest)
		return
	}
	client, s3Bucket, err := getS3Client(utils.ClusterFrom(r.Context()), bucket)
	if err != nil {
		utils.ResponseError(w, err)
		return
	}

	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), listingSyncTimeout)
	defer cancel()

	lockCtx, cancelLock := context.WithTimeout(ctx, listingLockWait)
	unlock, err := lockListing(lockCtx, info.ID)
	cancelLock()
	if err != nil {
		utils.ResponseErrorStatus(w, errListingBusy, http.StatusConflict)
		return
	}
	defer unlock()

	deleted, err := removeListing(ctx, client, s3Bucket, indexDoc)
	forgetListingSync(info.ID)
	if err != nil {
		utils.ResponseError(w, fmt.Errorf("removed %d pages, then: %w", deleted, err))
		return
	}
	utils.ResponseSuccess(w, schema.DirectoryListingRemoval{Deleted: deleted})
}
