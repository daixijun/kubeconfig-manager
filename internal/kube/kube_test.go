package kube

import (
	"encoding/base64"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"k8s.io/client-go/tools/clientcmd"
)

func newTestManager(t *testing.T) *Manager {
	t.Helper()
	return &Manager{Path: filepath.Join(t.TempDir(), "config")}
}

func strPtr(s string) *string { return &s }
func boolPtr(b bool) *bool    { return &b }

// sampleA and sampleConflictA use the same entry names with different content.
const sampleA = `
apiVersion: v1
kind: Config
clusters:
- cluster:
    server: https://1.2.3.4:6443
    certificate-authority-data: QUJD
  name: cluster-a
contexts:
- context:
    cluster: cluster-a
    user: user-a
    namespace: ns-a
  name: ctx-a
current-context: ctx-a
preferences: {}
users:
- name: user-a
  user:
    token: token-a
`

const sampleConflictA = `
apiVersion: v1
kind: Config
clusters:
- cluster:
    server: https://9.9.9.9:6443
  name: cluster-a
contexts:
- context:
    cluster: cluster-a
    user: user-a
    namespace: ns-a
  name: ctx-a
current-context: ctx-a
preferences: {}
users:
- name: user-a
  user:
    token: token-changed
`

// sampleShared has two contexts sharing one cluster.
const sampleShared = `
apiVersion: v1
kind: Config
clusters:
- cluster:
    server: https://1.2.3.4:6443
  name: cluster-a
contexts:
- context:
    cluster: cluster-a
    user: user-a
  name: ctx-a
- context:
    cluster: cluster-a
    user: user-b
  name: ctx-b
current-context: ctx-a
preferences: {}
users:
- name: user-a
  user:
    token: token-a
- name: user-b
  user:
    token: token-b
`

func TestImportIntoEmpty(t *testing.T) {
	m := newTestManager(t)
	res, err := m.Import(sampleA, ConflictRename)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(res.Added, []string{"ctx-a"}) || len(res.Renamed) != 0 {
		t.Fatalf("unexpected result: %+v", res)
	}
	list, err := m.ListContexts()
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 {
		t.Fatalf("want 1 context, got %d", len(list))
	}
	c := list[0]
	if c.Name != "ctx-a" || c.Server != "https://1.2.3.4:6443" ||
		c.Namespace != "ns-a" || c.AuthType != "token" {
		t.Fatalf("unexpected context info: %+v", c)
	}
}

func TestImportRenamePolicy(t *testing.T) {
	m := newTestManager(t)
	if _, err := m.Import(sampleA, ConflictRename); err != nil {
		t.Fatal(err)
	}
	res, err := m.Import(sampleConflictA, ConflictRename)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(res.Renamed, []string{"ctx-a-1 <- ctx-a"}) {
		t.Fatalf("renamed = %v", res.Renamed)
	}
	cfg, err := m.Load()
	if err != nil {
		t.Fatal(err)
	}
	if got := cfg.Contexts["ctx-a-1"]; got == nil || got.Cluster != "cluster-a-1" || got.AuthInfo != "user-a-1" {
		t.Fatalf("renamed context has wrong refs: %+v", got)
	}
	if cluster := cfg.Clusters["cluster-a-1"]; cluster == nil || cluster.Server != "https://9.9.9.9:6443" {
		t.Fatalf("renamed cluster wrong: %+v", cluster)
	}
	if auth := cfg.AuthInfos["user-a-1"]; auth == nil || auth.Token != "token-changed" {
		t.Fatalf("renamed user wrong: %+v", auth)
	}
	// Original entries untouched.
	if cfg.Clusters["cluster-a"].Server != "https://1.2.3.4:6443" {
		t.Fatal("original cluster was modified")
	}
}

func TestImportOverwritePolicy(t *testing.T) {
	m := newTestManager(t)
	if _, err := m.Import(sampleA, ConflictOverwrite); err != nil {
		t.Fatal(err)
	}
	res, err := m.Import(sampleConflictA, ConflictOverwrite)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(res.Overwritten, []string{"ctx-a"}) {
		t.Fatalf("overwritten = %v", res.Overwritten)
	}
	cfg, _ := m.Load()
	if len(cfg.Clusters) != 1 || cfg.Clusters["cluster-a"].Server != "https://9.9.9.9:6443" {
		t.Fatalf("cluster not overwritten: %+v", cfg.Clusters)
	}
	if cfg.AuthInfos["user-a"].Token != "token-changed" {
		t.Fatal("user not overwritten")
	}
}

func TestImportUnchangedSkipsIdentical(t *testing.T) {
	m := newTestManager(t)
	if _, err := m.Import(sampleA, ConflictRename); err != nil {
		t.Fatal(err)
	}
	res, err := m.Import(sampleA, ConflictRename)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(res.Unchanged, []string{"ctx-a"}) {
		t.Fatalf("unchanged = %v", res.Unchanged)
	}
	cfg, _ := m.Load()
	if len(cfg.Contexts) != 1 || cfg.Contexts["ctx-a-1"] != nil {
		t.Fatalf("identical re-import created entries: %+v", cfg.Contexts)
	}
	if len(cfg.Clusters) != 1 {
		t.Fatalf("orphan cluster leaked: %+v", cfg.Clusters)
	}
}

func TestImportInvalidYaml(t *testing.T) {
	m := newTestManager(t)
	if _, err := m.Import("not: [valid: kubeconfig", ConflictRename); err == nil {
		t.Fatal("expected error for invalid yaml")
	}
	if _, err := m.Import("apiVersion: v1\nkind: Config\n", ConflictRename); err == nil {
		t.Fatal("expected error for config without contexts")
	}
}

func TestDeleteContextPurge(t *testing.T) {
	m := newTestManager(t)
	if _, err := m.Import(sampleShared, ConflictRename); err != nil {
		t.Fatal(err)
	}
	// ctx-a is current; deleting it must clear current-context.
	if err := m.DeleteContext("ctx-a", true); err != nil {
		t.Fatal(err)
	}
	cfg, _ := m.Load()
	if cfg.Contexts["ctx-a"] != nil {
		t.Fatal("ctx-a not deleted")
	}
	if cfg.CurrentContext != "" {
		t.Fatalf("current-context = %q, want empty", cfg.CurrentContext)
	}
	// cluster-a is shared with ctx-b, must survive; user-a is orphaned.
	if cfg.Clusters["cluster-a"] == nil {
		t.Fatal("shared cluster was purged")
	}
	if cfg.AuthInfos["user-a"] != nil {
		t.Fatal("orphan user was not purged")
	}
	if cfg.AuthInfos["user-b"] == nil {
		t.Fatal("user-b should survive")
	}

	// Without purge, orphans are kept.
	if _, err := m.Import(sampleShared, ConflictRename); err != nil {
		t.Fatal(err)
	}
	if err := m.DeleteContext("ctx-b", false); err != nil {
		t.Fatal(err)
	}
	cfg, _ = m.Load()
	if cfg.AuthInfos["user-b"] == nil {
		t.Fatal("user-b should be kept without purge")
	}
}

func TestRenameAndSwitchContext(t *testing.T) {
	m := newTestManager(t)
	if _, err := m.Import(sampleA, ConflictRename); err != nil {
		t.Fatal(err)
	}
	if err := m.RenameContext("ctx-a", "prod"); err != nil {
		t.Fatal(err)
	}
	cfg, _ := m.Load()
	if cfg.Contexts["prod"] == nil || cfg.Contexts["ctx-a"] != nil {
		t.Fatal("rename failed")
	}
	if cfg.CurrentContext != "prod" {
		t.Fatalf("current-context = %q, want prod (was current before rename)", cfg.CurrentContext)
	}

	if err := m.SwitchContext("nope"); err == nil {
		t.Fatal("switch to missing context should fail")
	}
	if err := m.RenameContext("prod", "prod"); err != nil {
		t.Fatalf("rename to same name should be a no-op: %v", err)
	}
}

func TestUpdateContext(t *testing.T) {
	m := newTestManager(t)
	if _, err := m.Import(sampleA, ConflictRename); err != nil {
		t.Fatal(err)
	}
	err := m.UpdateContext("ctx-a", UpdateFields{
		Server:    strPtr("https://5.6.7.8:6443"),
		Namespace: strPtr("ns-x"),
		Token:     strPtr("new-token"),
		// sampleA ships a CA; clear it because it cannot coexist with
		// insecure-skip-tls-verify.
		CertificateAuthorityData: strPtr(""),
		InsecureSkipTLSVerify:    boolPtr(true),
	})
	if err != nil {
		t.Fatal(err)
	}
	cfg, _ := m.Load()
	ctx := cfg.Contexts["ctx-a"]
	if ctx.Namespace != "ns-x" {
		t.Fatalf("namespace = %q", ctx.Namespace)
	}
	cluster := cfg.Clusters[ctx.Cluster]
	if cluster.Server != "https://5.6.7.8:6443" || !cluster.InsecureSkipTLSVerify {
		t.Fatalf("cluster not updated: %+v", cluster)
	}
	if cfg.AuthInfos[ctx.AuthInfo].Token != "new-token" {
		t.Fatal("token not updated")
	}
}

func TestExportContexts(t *testing.T) {
	m := newTestManager(t)
	if _, err := m.Import(sampleShared, ConflictRename); err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(t.TempDir(), "export.yaml")
	path, err := m.ExportContexts([]string{"ctx-b"}, dest)
	if err != nil {
		t.Fatal(err)
	}
	if path != dest {
		t.Fatalf("path = %q", path)
	}
	data, err := os.ReadFile(dest)
	if err != nil {
		t.Fatal(err)
	}
	exported, err := clientcmd.Load(data)
	if err != nil {
		t.Fatal(err)
	}
	if len(exported.Contexts) != 1 || exported.Contexts["ctx-b"] == nil {
		t.Fatalf("exported contexts: %+v", exported.Contexts)
	}
	if exported.CurrentContext != "ctx-b" {
		t.Fatalf("exported current = %q", exported.CurrentContext)
	}
	if exported.AuthInfos["user-b"].Token != "token-b" {
		t.Fatal("credentials lost in export")
	}
	if strings.Contains(string(data), "ctx-a") {
		t.Fatal("export contains unselected context")
	}

	if _, err := m.ExportContexts(nil, dest); err == nil {
		t.Fatal("export without selection should fail")
	}
	if _, err := m.ExportContexts([]string{"missing"}, dest); err == nil {
		t.Fatal("export of missing context should fail")
	}
}

func TestContextKubeconfig(t *testing.T) {
	m := newTestManager(t)
	if _, err := m.Import(sampleShared, ConflictRename); err != nil {
		t.Fatal(err)
	}
	text, err := m.ContextKubeconfig("ctx-b")
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := clientcmd.Load([]byte(text))
	if err != nil {
		t.Fatalf("returned YAML does not parse: %v", err)
	}
	if len(cfg.Contexts) != 1 || cfg.Contexts["ctx-b"] == nil {
		t.Fatalf("contexts = %+v", cfg.Contexts)
	}
	if cfg.CurrentContext != "ctx-b" {
		t.Fatalf("current = %q", cfg.CurrentContext)
	}
	if cfg.AuthInfos["user-b"].Token != "token-b" {
		t.Fatal("credentials lost")
	}
	if strings.Contains(text, "ctx-a") {
		t.Fatal("contains other contexts")
	}

	if _, err := m.ContextKubeconfig("missing"); err == nil {
		t.Fatal("missing context should fail")
	}
}

func TestSaveCreatesBackup(t *testing.T) {
	m := newTestManager(t)
	if _, err := m.Import(sampleA, ConflictRename); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(m.Path)
	if err := m.RenameContext("ctx-a", "ctx-a-renamed"); err != nil {
		t.Fatal(err)
	}
	backupDir := filepath.Join(filepath.Dir(m.Path), backupDirname)
	entries, err := os.ReadDir(backupDir)
	if err != nil || len(entries) != 1 {
		t.Fatalf("want 1 backup, got %d (err %v)", len(entries), err)
	}
	data, _ := os.ReadFile(filepath.Join(backupDir, entries[0].Name()))
	if string(data) != string(before) {
		t.Fatal("backup content does not match previous version")
	}
}

func TestSwitchContextDoesNotBackup(t *testing.T) {
	m := newTestManager(t)
	if _, err := m.Import(sampleA, ConflictRename); err != nil {
		t.Fatal(err)
	}
	if err := m.SwitchContext("ctx-a"); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(m.Path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "current-context: ctx-a") {
		t.Fatal("switch did not update current-context")
	}
	backupDir := filepath.Join(filepath.Dir(m.Path), backupDirname)
	if entries, err := os.ReadDir(backupDir); err == nil && len(entries) > 0 {
		t.Fatalf("switching must not create backups, got %d", len(entries))
	}
}

func TestResolveConfigPath(t *testing.T) {
	t.Setenv("KUBECONFIG", "")
	want := filepath.Join(homeDir(t), ".kube", "config")
	if got := ResolveConfigPath(); got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
	t.Setenv("KUBECONFIG", "/tmp/a:/tmp/b")
	if got := ResolveConfigPath(); got != "/tmp/a" {
		t.Fatalf("got %q, want /tmp/a", got)
	}
}

func homeDir(t *testing.T) string {
	t.Helper()
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	return home
}

const testCertPEM = `-----BEGIN CERTIFICATE-----
MIIBkTCB+wIJAKoXJY0qG2hPMA0GCSqGSIb3DQEBCwUAMBExDzAFBgNVBAMMBmNl
cnQtYTAeFw0yNjA5MTEwNjAwMDBaFw0yNzA5MTEwNjAwMDBaMBExDzAFBgNVBAMM
BmNlcnQtYTANBgkqhkiG9w0BAQEFAANCADED
-----END CERTIFICATE-----`

const testKeyPEM = `-----BEGIN PRIVATE KEY-----
MIIBVAIBADANBgkqhkiG9w0BAQEFAASCAUAmggECAZIIBIAZ
-----END PRIVATE KEY-----`

func TestUpdateContextClientCert(t *testing.T) {
	m := newTestManager(t)
	if _, err := m.Import(sampleA, ConflictRename); err != nil {
		t.Fatal(err)
	}
	if err := m.UpdateContext("ctx-a", UpdateFields{
		ClientCertData: strPtr(testCertPEM),
		ClientKeyData:  strPtr(testKeyPEM),
	}); err != nil {
		t.Fatal(err)
	}
	cfg, _ := m.Load()
	auth := cfg.AuthInfos[cfg.Contexts["ctx-a"].AuthInfo]
	if string(auth.ClientCertificateData) != testCertPEM+"\n" {
		t.Fatalf("cert data = %q", auth.ClientCertificateData)
	}
	if string(auth.ClientKeyData) != testKeyPEM+"\n" {
		t.Fatalf("key data = %q", auth.ClientKeyData)
	}
	if authType(auth) != "client-cert" {
		t.Fatalf("authType = %q", authType(auth))
	}

	// The base64 form (as found inside kubeconfig files) must be accepted too.
	b64 := base64.StdEncoding.EncodeToString([]byte(testCertPEM))
	if err := m.UpdateContext("ctx-a", UpdateFields{ClientCertData: strPtr(b64)}); err != nil {
		t.Fatal(err)
	}
	cfg, _ = m.Load()
	auth = cfg.AuthInfos[cfg.Contexts["ctx-a"].AuthInfo]
	if string(auth.ClientCertificateData) != testCertPEM+"\n" {
		t.Fatalf("base64 input not decoded: %q", auth.ClientCertificateData)
	}

	// Clearing the pair must drop the credential entirely.
	if err := m.UpdateContext("ctx-a", UpdateFields{
		ClientCertData: strPtr(""),
		ClientKeyData:  strPtr(""),
	}); err != nil {
		t.Fatal(err)
	}
	cfg, _ = m.Load()
	auth = cfg.AuthInfos[cfg.Contexts["ctx-a"].AuthInfo]
	if len(auth.ClientCertificateData) > 0 || len(auth.ClientKeyData) > 0 {
		t.Fatal("cert credential not cleared")
	}
	if authType(auth) != "token" {
		t.Fatalf("authType after clear = %q", authType(auth))
	}
}

func TestUpdateContextClientCertPairing(t *testing.T) {
	m := newTestManager(t)
	if _, err := m.Import(sampleA, ConflictRename); err != nil {
		t.Fatal(err)
	}
	err := m.UpdateContext("ctx-a", UpdateFields{ClientCertData: strPtr(testCertPEM)})
	if err == nil || !strings.Contains(err.Error(), "成对") {
		t.Fatalf("expected pairing error, got %v", err)
	}
	err = m.UpdateContext("ctx-a", UpdateFields{ClientCertData: strPtr("not pem, not base64!!")})
	if err == nil || !strings.Contains(err.Error(), "客户端证书") {
		t.Fatalf("expected format error, got %v", err)
	}
}

func TestGetContextDetailClientCert(t *testing.T) {
	m := newTestManager(t)
	if _, err := m.Import(sampleA, ConflictRename); err != nil {
		t.Fatal(err)
	}
	if err := m.UpdateContext("ctx-a", UpdateFields{
		ClientCertData: strPtr(testCertPEM),
		ClientKeyData:  strPtr(testKeyPEM),
	}); err != nil {
		t.Fatal(err)
	}
	detail, err := m.GetContextDetail("ctx-a")
	if err != nil {
		t.Fatal(err)
	}
	if detail.AuthType != "client-cert" || detail.ClientCert != testCertPEM+"\n" || detail.ClientKey != testKeyPEM+"\n" {
		t.Fatalf("detail = %+v", detail)
	}
}

func TestUpdateContextCertificateAuthority(t *testing.T) {
	m := newTestManager(t)
	if _, err := m.Import(sampleA, ConflictRename); err != nil {
		t.Fatal(err)
	}
	// sampleA's cluster starts with certificate-authority-data: QUJD.
	if err := m.UpdateContext("ctx-a", UpdateFields{CertificateAuthorityData: strPtr(testCertPEM)}); err != nil {
		t.Fatal(err)
	}
	cfg, _ := m.Load()
	cluster := cfg.Clusters[cfg.Contexts["ctx-a"].Cluster]
	if string(cluster.CertificateAuthorityData) != testCertPEM+"\n" {
		t.Fatalf("CA data = %q", cluster.CertificateAuthorityData)
	}

	// The base64 form must decode to the same PEM.
	b64 := base64.StdEncoding.EncodeToString([]byte(testCertPEM))
	if err := m.UpdateContext("ctx-a", UpdateFields{CertificateAuthorityData: strPtr(b64)}); err != nil {
		t.Fatal(err)
	}
	cfg, _ = m.Load()
	cluster = cfg.Clusters[cfg.Contexts["ctx-a"].Cluster]
	if string(cluster.CertificateAuthorityData) != testCertPEM+"\n" {
		t.Fatalf("base64 CA not decoded: %q", cluster.CertificateAuthorityData)
	}

	// CA + insecure-skip-tls-verify is rejected (client-go semantics).
	err := m.UpdateContext("ctx-a", UpdateFields{InsecureSkipTLSVerify: boolPtr(true)})
	if err == nil || !strings.Contains(err.Error(), "不能同时") {
		t.Fatalf("expected insecure/CA conflict, got %v", err)
	}

	// After clearing the CA the same switch must be accepted.
	if err := m.UpdateContext("ctx-a", UpdateFields{CertificateAuthorityData: strPtr("")}); err != nil {
		t.Fatal(err)
	}
	if err := m.UpdateContext("ctx-a", UpdateFields{InsecureSkipTLSVerify: boolPtr(true)}); err != nil {
		t.Fatal(err)
	}
	// And setting a CA while insecure is on is refused again.
	err = m.UpdateContext("ctx-a", UpdateFields{CertificateAuthorityData: strPtr(testCertPEM)})
	if err == nil || !strings.Contains(err.Error(), "不能同时") {
		t.Fatalf("expected insecure/CA conflict, got %v", err)
	}

	detail, err := m.GetContextDetail("ctx-a")
	if err != nil {
		t.Fatal(err)
	}
	if !detail.InsecureSkipTLSVerify || detail.CertificateAuthorityData != "" {
		t.Fatalf("detail after clear = %+v", detail)
	}
}
