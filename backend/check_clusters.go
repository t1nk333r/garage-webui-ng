package main

import (
	"context"
	"fmt"
	"os"
	"sort"
	"text/tabwriter"

	"github.com/d7eeem/garage-webui-ng/router"
	"github.com/d7eeem/garage-webui-ng/store"
	"github.com/d7eeem/garage-webui-ng/utils"
)

// runCheckClusters is -check-clusters: it loads every cluster the server
// would (garage.toml and the environment, CLUSTERS_FILE, the ones added in
// Settings), asks each one's admin API for its health with its token and
// checks that its S3 API answers. Run it after editing CLUSTERS_FILE and
// before restarting. Exit code 1 when any cluster fails or cannot be loaded.
func runCheckClusters() int {
	if err := utils.Garage.LoadConfig(); err != nil {
		fmt.Fprintf(os.Stderr, "note: cannot load garage config: %v\n", err)
	}
	if path := os.Getenv("CLUSTERS_FILE"); path != "" {
		extra, err := utils.LoadClusters(path)
		if err != nil {
			fmt.Fprintf(os.Stderr, "CLUSTERS_FILE: %v\n", err)
			return 1
		}
		utils.SetExtraClusters(extra)
	}

	st, code := openCLIStore()
	if st == nil {
		return code
	}
	defer st.Close()
	store.SetDefault(st)
	if err := router.ReloadStoredClusters(context.Background()); err != nil {
		fmt.Fprintf(os.Stderr, "cannot load the clusters added in Settings: %v\n", err)
		return 1
	}

	failed := false
	w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "CLUSTER\tSOURCE\tADMIN API\tS3 API\tGARAGE")
	for _, c := range utils.Clusters() {
		p := utils.ProbeCluster(context.Background(), c.GetAdminEndpoint(), c.GetAdminKey(), c.GetS3Endpoint())
		admin := p.Admin
		if p.AdminStatus != 0 {
			admin = fmt.Sprintf("%s (HTTP %d)", p.Admin, p.AdminStatus)
		}
		if !p.OK() {
			failed = true
		}
		fmt.Fprintf(w, "%s (%s)\t%s\t%s\t%s\t%s\n", c.DisplayName(), c.ID, c.Source, admin, p.S3, orDash(p.GarageVersion))
	}
	problems := router.StoredClusterProblems()
	ids := make([]string, 0, len(problems))
	for id := range problems {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		failed = true
		fmt.Fprintf(w, "%s\t%s\tnot loaded: %s\t-\t-\n", id, utils.SourceSettings, problems[id])
	}
	if err := w.Flush(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	if failed {
		return 1
	}
	return 0
}

func orDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}
