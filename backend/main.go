package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/d7eeem/garage-webui-ng/middleware"
	"github.com/d7eeem/garage-webui-ng/router"
	"github.com/d7eeem/garage-webui-ng/store"
	"github.com/d7eeem/garage-webui-ng/ui"
	"github.com/d7eeem/garage-webui-ng/utils"

	"github.com/joho/godotenv"
)

func main() {
	godotenv.Load()

	// -health runs a lightweight self-probe used by the container HEALTHCHECK:
	// it issues a local HTTP request and exits 0 (healthy) or 1 (unhealthy), so
	// the runtime image needs no shell or curl.
	healthCheck := flag.Bool("health", false, "probe the local server, then exit 0 if it is healthy or 1 if not")

	// Offline account recovery. These operate directly on the SQLite file at
	// DB_PATH and are deliberately not reachable over HTTP — an unauthenticated
	// password-reset endpoint would be a backdoor. Passwords are prompted for,
	// never passed as arguments (argv leaks into shell history and `ps`).
	resetPassword := flag.String("reset-password", "", "set a new password for `username` and exit; prompts for the password and needs write access to the database at DB_PATH")
	createAdmin := flag.String("create-admin", "", "create an administrator called `username` and exit; prompts for the password")
	listUsers := flag.Bool("list-users", false, "list accounts in the user database and exit")
	showVersion := flag.Bool("version", false, "print the version and exit")
	checkClusters := flag.Bool("check-clusters", false, "check that every configured Garage cluster answers with its admin token, then exit 0 if all do or 1 if not")

	flag.Parse()

	// -version is the cheapest possible branch: it must not need a database or
	// a Garage connection, so it runs before anything else.
	if *showVersion {
		fmt.Println(Version())
		return
	}

	// -health stays the first and cheapest branch: it is the container
	// HEALTHCHECK and runs on every probe interval.
	if *healthCheck {
		os.Exit(runHealthCheck())
	}

	// Trust the extra CAs before anything connects out, -check-clusters
	// included. A bad file is fatal, like any other startup setting.
	if n, err := utils.LoadExtraCAs(os.Getenv("EXTRA_CA_CERTS")); err != nil {
		log.Fatalf("EXTRA_CA_CERTS: %v", err)
	} else if n > 0 {
		log.Printf("trusting %d extra CA certificates from %s", n, os.Getenv("EXTRA_CA_CERTS"))
	}

	switch {
	case *checkClusters:
		os.Exit(runCheckClusters())
	case *listUsers:
		os.Exit(runListUsers())
	case *resetPassword != "":
		os.Exit(runResetPassword(*resetPassword))
	case *createAdmin != "":
		os.Exit(runCreateAdmin(*createAdmin))
	}

	// Initialize app
	utils.InitCacheManager()

	// Package router cannot import package main, so the version it reports
	// through GET /config and GET /update-check is pushed in here.
	router.AppVersion = Version()

	// Same reason: the release-signing public key lives in release_key.go
	// (package main) and router.ReleasePublicKey is how selfupdate.go reaches
	// it. An empty value here means the build cannot verify a release, and
	// every self-update path must refuse to run rather than skip verification.
	router.ReleasePublicKey = ReleasePublicKey()

	// Single sign-on is optional, but a half-set configuration cannot work,
	// so it stops startup rather than leaving a login button that fails.
	if name, err := router.CheckOIDCConfig(); err != nil {
		log.Fatalf("single sign-on: %v", err)
	} else if name != "" {
		log.Printf("Single sign-on enabled (%s).", name)
	}

	if err := utils.Garage.LoadConfig(); err != nil {
		log.Printf("Cannot load garage config: %v", err)
	}

	// Further clusters, managed beside the primary (utils/clusters.go). A
	// file the operator named but the process cannot use stops startup: a
	// switcher missing a cluster would look like that cluster being down.
	if path := os.Getenv("CLUSTERS_FILE"); path != "" {
		extra, err := utils.LoadClusters(path)
		if err != nil {
			log.Fatalf("clusters: %v", err)
		}
		utils.SetExtraClusters(extra)
		for _, c := range extra {
			log.Printf("Cluster %q (%s): admin API %s", c.ID, c.Name, c.GetAdminEndpoint())
		}
	}

	basePath := os.Getenv("BASE_PATH")
	host := utils.GetEnv("HOST", "0.0.0.0")
	port := utils.GetEnv("PORT", "3909")
	addr := fmt.Sprintf("%s:%s", host, port)

	// The user database is the one piece of state this service owns. Failing
	// to open it means nobody can log in and authentication is mandatory, so
	// there is nothing useful to serve — fail fast and loudly instead of
	// starting a UI that can only return errors.
	dbPath := store.DBPath()
	st, err := store.Open(dbPath)
	if err != nil {
		log.Fatalf("cannot open user database at %s: %v", dbPath, err)
	}
	defer st.Close()
	store.SetDefault(st)
	log.Printf("User database: %s", dbPath)

	// Sessions live in that database, so the store has to exist first. They
	// survive a restart; the only sign-out is the one the release that adds
	// this causes, because in-memory sessions are not carried over.
	sessionMgr := utils.InitSessionManager(st.Sessions())

	// One-time migration off the legacy environment variables. After this the
	// database is authoritative and AUTH_USER_PASS is ignored forever.
	imported, err := store.ImportLegacyUsers(
		context.Background(), st,
		utils.GetSecretEnv("AUTH_USER_PASS"),
		utils.GetSecretEnv("AUTH_VIEWER_USER_PASS"),
	)
	if err != nil {
		log.Printf("legacy user import failed: %v", err)
	}
	if imported > 0 {
		log.Printf("Initial administrator imported from AUTH_USER_PASS (%d user(s)).", imported)
	}

	// Clusters added in Settings. One that cannot be loaded (its token no
	// longer opens, say) is logged and shown in Settings, never fatal.
	if err := router.ReloadStoredClusters(context.Background()); err != nil {
		log.Printf("cannot load the clusters added in Settings: %v", err)
	}
	for _, c := range utils.Clusters() {
		if c.Source == utils.SourceSettings {
			log.Printf("Cluster %q (%s) from Settings: admin API %s", c.ID, c.Name, c.GetAdminEndpoint())
		}
	}

	if count, err := st.CountUsers(context.Background()); err != nil {
		log.Printf("cannot count users: %v", err)
	} else if count == 0 {
		log.Printf("No users configured. Open http://%s%s/setup to create the first administrator.", addr, basePath)
	}

	mux := http.NewServeMux()

	// Serve API
	apiPrefix := basePath + "/api"
	mux.Handle(apiPrefix+"/", http.StripPrefix(apiPrefix, router.HandleApiRouter()))

	// Static files
	ui.ServeUI(mux)

	// Redirect to UI if BASE_PATH is set
	if basePath != "" {
		mux.Handle("/", http.RedirectHandler(basePath, http.StatusMovedPermanently))
	}

	// Keeps generated directory-listing pages current (router/listing_refresher.go).
	listingCtx, cancelListing := context.WithCancel(context.Background())
	stopListing := router.StartListingRefresher(listingCtx)

	srv := &http.Server{
		Addr:    addr,
		Handler: middleware.SecurityHeaders(sessionMgr.LoadAndSave(mux)),
	}

	// Run the server in the background so the main goroutine can wait for a
	// termination signal and shut down gracefully.
	go func() {
		log.Printf("Starting server on http://%s", addr)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatal(err)
		}
	}()

	// Graceful shutdown: on SIGINT/SIGTERM stop accepting new connections and
	// give in-flight requests up to 10s to finish.
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	<-stop

	log.Println("Shutting down server...")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	// Background listing refreshes are abandoned rather than finished; the
	// next start's sweep picks up anything they would have written.
	cancelListing()
	if err := srv.Shutdown(ctx); err != nil {
		log.Printf("Graceful shutdown failed: %v", err)
		os.Exit(1)
	}
	listingStopped := make(chan struct{})
	go func() {
		stopListing()
		close(listingStopped)
	}()
	select {
	case <-listingStopped:
	case <-ctx.Done():
		log.Println("Directory listing refresher did not stop in time.")
	}
	log.Println("Server stopped cleanly.")
}

// runHealthCheck probes the local server on the configured PORT (honouring
// BASE_PATH) and returns a process exit code: 0 when the server answers with a
// non-server-error status, 1 otherwise. Used by the Docker HEALTHCHECK.
func runHealthCheck() int {
	port := utils.GetEnv("PORT", "3909")
	basePath := os.Getenv("BASE_PATH")
	url := fmt.Sprintf("http://127.0.0.1:%s%s/", port, basePath)

	client := &http.Client{Timeout: 3 * time.Second}
	resp, err := client.Get(url)
	if err != nil {
		fmt.Fprintln(os.Stderr, "health: request failed:", err)
		return 1
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 200 && resp.StatusCode < 400 {
		return 0
	}
	fmt.Fprintln(os.Stderr, "health: unexpected status:", resp.StatusCode)
	return 1
}
