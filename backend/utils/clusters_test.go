package utils

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeClustersFile(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "clusters.toml")
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestLoadClusters(t *testing.T) {
	tokenFile := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(tokenFile, []byte("file-token\r\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	path := writeClustersFile(t, `
[[cluster]]
id = "qassim"
name = "Qassim"
admin_url = "http://10.10.10.9:3903/"
admin_token_file = "`+tokenFile+`"
admin_token = "ignored-inline"
s3_url = "http://10.10.10.9:3900//"
web_public_url = "https://{bucket}.web.example/"

[[cluster]]
id = "lab-2"
admin_url = "https://lab.example:3903"
admin_token = "inline-token"
s3_url = "https://lab.example:3900"
s3_region = "lab"
s3_public_url = "https://s3.lab.example"
`)

	// The environment belongs to the primary; a cluster from the file must
	// never pick any of it up.
	t.Setenv("API_ADMIN_KEY", "primary-token")
	t.Setenv("API_BASE_URL", "http://primary:3903")
	t.Setenv("S3_ENDPOINT_URL", "http://primary:3900")
	t.Setenv("S3_PUBLIC_ENDPOINT_URL", "https://s3.primary.example")
	t.Setenv("S3_REGION", "primary")
	t.Setenv("S3_WEB_PUBLIC_URL", "https://web.primary.example")

	got, err := LoadClusters(path)
	if err != nil {
		t.Fatalf("LoadClusters: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("got %d clusters, want 2", len(got))
	}

	q := got[0]
	checks := []struct{ name, got, want string }{
		{"ID", q.ID, "qassim"},
		{"DisplayName", q.DisplayName(), "Qassim"},
		{"GetAdminEndpoint", q.GetAdminEndpoint(), "http://10.10.10.9:3903"},
		{"GetAdminKey (file wins)", q.GetAdminKey(), "file-token"},
		{"GetS3Endpoint", q.GetS3Endpoint(), "http://10.10.10.9:3900"},
		{"GetS3PublicEndpoint (falls back)", q.GetS3PublicEndpoint(), "http://10.10.10.9:3900"},
		{"GetS3Region (default)", q.GetS3Region(), "garage"},
		{"GetWebPublicURL", q.GetWebPublicURL(), "https://{bucket}.web.example"},
		{"Config region", q.Config.S3API.S3Region, "garage"},

		{"DisplayName (defaults to ID)", got[1].DisplayName(), "lab-2"},
		{"GetAdminKey (inline)", got[1].GetAdminKey(), "inline-token"},
		{"GetS3Region", got[1].GetS3Region(), "lab"},
		{"GetS3PublicEndpoint", got[1].GetS3PublicEndpoint(), "https://s3.lab.example"},
	}
	for _, c := range checks {
		if c.got != c.want {
			t.Errorf("%s = %q, want %q", c.name, c.got, c.want)
		}
	}
	if q.IsSharingEnabled() {
		t.Error("qassim has no s3_public_url but reports sharing on")
	}
	if !got[1].IsSharingEnabled() {
		t.Error("lab-2 has an s3_public_url but reports sharing off")
	}
}

func TestLoadClustersRejects(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "no-such-token")
	base := func(extra string) string {
		return "[[cluster]]\n" + extra
	}
	const ok = "admin_url = \"http://a:3903\"\nadmin_token = \"s3cr3t-value\"\ns3_url = \"http://a:3900\"\n"

	for _, tc := range []struct {
		name, body, want string
	}{
		{"no id", base(ok), "id must be"},
		{"upper-case id", base("id = \"Qassim\"\n" + ok), "id must be"},
		{"id with a slash", base("id = \"a/b\"\n" + ok), "id must be"},
		{"the primary's id", base("id = \"default\"\n" + ok), "is the primary cluster's"},
		{"a repeated id", base("id = \"x\"\n"+ok) + base("id = \"x\"\n"+ok), "used twice"},
		{"no admin_url", base("id = \"x\"\nadmin_token = \"s3cr3t-value\"\ns3_url = \"http://a:3900\"\n"), "admin_url is required"},
		{"no s3_url", base("id = \"x\"\nadmin_token = \"s3cr3t-value\"\nadmin_url = \"http://a:3903\"\n"), "s3_url is required"},
		{"a URL without a scheme", base("id = \"x\"\nadmin_token = \"s3cr3t-value\"\nadmin_url = \"a:3903\"\ns3_url = \"http://a:3900\"\n"), "admin_url must be"},
		{"no token", base("id = \"x\"\nadmin_url = \"http://a:3903\"\ns3_url = \"http://a:3900\"\n"), "admin_token"},
		{"an unreadable token file", base("id = \"x\"\nadmin_token_file = \"" + missing + "\"\nadmin_url = \"http://a:3903\"\ns3_url = \"http://a:3900\"\n"), "cannot read admin_token_file"},
		{"bad TOML", "[[cluster]\n", "cannot parse"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := LoadClusters(writeClustersFile(t, tc.body))
			if err == nil {
				t.Fatal("LoadClusters accepted it")
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Errorf("error %q does not mention %q", err, tc.want)
			}
			if strings.Contains(err.Error(), "s3cr3t-value") {
				t.Errorf("error quotes the token: %q", err)
			}
		})
	}

	if _, err := LoadClusters(filepath.Join(t.TempDir(), "absent.toml")); err == nil {
		t.Error("a missing CLUSTERS_FILE was accepted")
	}
}

func TestClusterRegistry(t *testing.T) {
	path := writeClustersFile(t, "[[cluster]]\nid = \"two\"\nadmin_url = \"http://a:3903\"\nadmin_token = \"t\"\ns3_url = \"http://a:3900\"\n")
	extra, err := LoadClusters(path)
	if err != nil {
		t.Fatal(err)
	}
	SetExtraClusters(extra)
	t.Cleanup(func() { SetExtraClusters(nil) })

	all := Clusters()
	if len(all) != 2 || all[0] != Garage || all[1].ID != "two" {
		t.Fatalf("Clusters() = %v", all)
	}
	if ClusterByID(DefaultClusterID) != Garage || ClusterByID("two") != extra[0] || ClusterByID("three") != nil {
		t.Error("ClusterByID resolves the wrong cluster")
	}

	if ClusterFrom(context.Background()) != Garage {
		t.Error("a request naming no cluster does not go to the primary")
	}
	if ClusterFrom(WithCluster(context.Background(), extra[0])) != extra[0] {
		t.Error("WithCluster is not read back by ClusterFrom")
	}

	t.Setenv("CLUSTER_NAME", "")
	if Garage.DisplayName() != "Garage" {
		t.Errorf("primary name without CLUSTER_NAME = %q, want Garage", Garage.DisplayName())
	}
	t.Setenv("CLUSTER_NAME", "Mars")
	if Garage.DisplayName() != "Mars" {
		t.Errorf("primary name = %q, want Mars", Garage.DisplayName())
	}
}
