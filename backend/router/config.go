package router

import (
	"github.com/d7eeem/garage-webui-ng/schema"
	"github.com/d7eeem/garage-webui-ng/utils"
	"net/http"
)

type Config struct{}

// AppVersion is the running build's version string (see backend/version.go).
// Package router cannot import package main, so main() pushes the value in
// here once at startup, the same way it installs the utils.Garage / store
// singletons. Defaults to "dev" so a handler running before that assignment
// (there is none today, but nothing enforces it) still returns something
// honest rather than an empty string.
var AppVersion = "dev"

// ReleasePublicKey is the hex ed25519 public key releases are signed with,
// injected from main at startup because release_key.go is package main and Go
// forbids importing it. Empty means this build cannot verify a release, and
// every self-update path must refuse to run — see selfupdate.go.
var ReleasePublicKey string

// GET /config — the browser-safe settings of the cluster the request is
// addressed to.
func (c *Config) GetAll(w http.ResponseWriter, r *http.Request) {
	cluster := utils.ClusterFrom(r.Context())
	resp := schema.NewConfigResponse(cluster.Config)
	resp.Sharing = cluster.IsSharingEnabled()
	resp.S3Web.PublicURL = cluster.GetWebPublicURL()
	resp.Version = AppVersion
	utils.ResponseSuccess(w, resp)
}

// GET /clusters — the clusters this UI manages, the primary first, for the
// cluster switcher. IDs and names only: endpoints and tokens stay here.
func (c *Config) GetClusters(w http.ResponseWriter, r *http.Request) {
	all := utils.Clusters()
	out := make([]schema.ClusterInfo, 0, len(all))
	for _, cl := range all {
		out = append(out, schema.ClusterInfo{
			ID:      cl.ID,
			Name:    cl.DisplayName(),
			Primary: cl.ID == utils.DefaultClusterID,
		})
	}
	utils.ResponseSuccess(w, out)
}
