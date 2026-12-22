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

// sampleB names its context, cluster and user differently from sampleA.
const sampleB = `
apiVersion: v1
kind: Config
clusters:
- cluster:
    server: https://5.6.7.8:6443
  name: cluster-b
contexts:
- context:
    cluster: cluster-b
    user: user-b
    namespace: ns-b
  name: ctx-b
current-context: ctx-b
preferences: {}
users:
- name: user-b
  user:
    token: token-b
`

// sampleExecA replaces sampleA's token + CA cluster with an exec credential
// and an insecure cluster, none of which the edit form can express whole.
const sampleExecA = `
apiVersion: v1
kind: Config
clusters:
- cluster:
    server: https://1.2.3.4:6443
    insecure-skip-tls-verify: true
  name: cluster-a
contexts:
- context:
    cluster: cluster-a
    user: user-a
  name: ctx-a
users:
- name: user-a
  user:
    exec:
      apiVersion: client.authentication.k8s.io/v1
      command: aws
      args:
      - eks
      - get-token
`

// sampleSharedUserChange keeps sampleShared's cluster-a as it is and only
// changes user-a's token.
const sampleSharedUserChange = `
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
users:
- name: user-a
  user:
    token: token-changed
`

// sampleMulti holds two contexts, its current-context being the second.
const sampleMulti = `
apiVersion: v1
kind: Config
clusters:
- cluster:
    server: https://b.example.com:6443
  name: cluster-b
- cluster:
    server: https://c.example.com:6443
  name: cluster-c
contexts:
- context:
    cluster: cluster-b
    user: user-b
  name: ctx-b
- context:
    cluster: cluster-c
    user: user-c
  name: ctx-c
current-context: ctx-c
users:
- name: user-b
  user:
    token: token-b
- name: user-c
  user:
    token: token-c
`

// sampleInsecureWithCA combines insecure-skip-tls-verify with a CA.
const sampleInsecureWithCA = `
apiVersion: v1
kind: Config
clusters:
- cluster:
    server: https://1.2.3.4:6443
    insecure-skip-tls-verify: true
    certificate-authority-data: QUJD
  name: cluster-a
contexts:
- context:
    cluster: cluster-a
    user: user-a
  name: ctx-a
users:
- name: user-a
  user:
    token: token-a
`

func TestSummarizeKubeconfig(t *testing.T) {
	// The context carrying the edited context's name wins over the rest.
	s, err := SummarizeKubeconfig(sampleA, "ctx-a")
	if err != nil {
		t.Fatal(err)
	}
	if s.Source != "ctx-a" || s.Picked != "name" || s.Cluster != "cluster-a" || s.AuthInfo != "user-a" ||
		s.Server != "https://1.2.3.4:6443" || s.Namespace != "ns-a" || s.AuthType != "token" || s.Contexts != 1 {
		t.Fatalf("summary = %+v", s)
	}

	// A single context of another name is the only candidate.
	s, err = SummarizeKubeconfig(sampleB, "ctx-a")
	if err != nil {
		t.Fatal(err)
	}
	if s.Source != "ctx-b" || s.Picked != "only" {
		t.Fatalf("summary = %+v", s)
	}

	// Several contexts: the same-named one, else the current-context.
	s, err = SummarizeKubeconfig(sampleMulti, "ctx-b")
	if err != nil {
		t.Fatal(err)
	}
	if s.Source != "ctx-b" || s.Picked != "name" || s.Contexts != 2 {
		t.Fatalf("summary = %+v", s)
	}
	s, err = SummarizeKubeconfig(sampleMulti, "ctx-a")
	if err != nil {
		t.Fatal(err)
	}
	if s.Source != "ctx-c" || s.Picked != "current" || s.Server != "https://c.example.com:6443" {
		t.Fatalf("summary = %+v", s)
	}

	s, err = SummarizeKubeconfig(sampleExecA, "ctx-a")
	if err != nil {
		t.Fatal(err)
	}
	if s.AuthType != "exec" || s.ExecCommand != "aws eks get-token" {
		t.Fatalf("summary = %+v", s)
	}

	// Rejections, each naming the reason.
	noCurrent := strings.Replace(sampleMulti, "current-context: ctx-c", "", 1)
	for _, tc := range []struct{ content, want string }{
		{"", "没有 context"},
		{"not: [valid: kubeconfig", "不是有效的 kubeconfig"},
		{noCurrent, "2 个 context"},
		{strings.Replace(sampleA, "    server: https://1.2.3.4:6443\n    certificate-authority-data: QUJD\n  name: cluster-a\n", "", 1), "cluster \"cluster-a\" 不在内容中"},
		{strings.Replace(sampleA, "- name: user-a\n  user:\n    token: token-a\n", "", 1), "user \"user-a\" 不在内容中"},
		{sampleInsecureWithCA, "不能同时"},
	} {
		if _, err := SummarizeKubeconfig(tc.content, "ctx-a"); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("content %q: got %v, want error containing %q", tc.content, err, tc.want)
		}
	}
}

func TestReplaceContextOverwritesOwnEntries(t *testing.T) {
	m := newTestManager(t)
	if _, err := m.Import(sampleA, ConflictRename); err != nil {
		t.Fatal(err)
	}
	res, err := m.ReplaceContext("ctx-a", sampleExecA)
	if err != nil {
		t.Fatal(err)
	}
	cfg, _ := m.Load()
	ctx := cfg.Contexts["ctx-a"]
	if ctx == nil || ctx.Cluster != "cluster-a" || ctx.AuthInfo != "user-a" || ctx.Namespace != "" {
		t.Fatalf("context = %+v", ctx)
	}
	// The cluster is replaced whole: the CA sampleA carried is gone.
	cluster := cfg.Clusters["cluster-a"]
	if cluster.Server != "https://1.2.3.4:6443" || !cluster.InsecureSkipTLSVerify || len(cluster.CertificateAuthorityData) > 0 {
		t.Fatalf("cluster = %+v", cluster)
	}
	// So is the user: the token makes way for the exec credential.
	auth := cfg.AuthInfos["user-a"]
	if auth.Token != "" || auth.Exec == nil || auth.Exec.Command != "aws" || len(auth.Exec.Args) != 2 {
		t.Fatalf("auth = %+v", auth)
	}
	if authType(auth) != "exec" {
		t.Fatalf("authType = %q", authType(auth))
	}
	if len(cfg.Clusters) != 1 || len(cfg.AuthInfos) != 1 {
		t.Fatalf("entries leaked: %+v %+v", cfg.Clusters, cfg.AuthInfos)
	}
	if res.Source != "ctx-a" || res.Cluster != "cluster-a" || res.AuthInfo != "user-a" ||
		res.RenamedCluster != "" || res.RenamedAuth != "" || res.RemovedClusters != nil || res.RemovedAuths != nil {
		t.Fatalf("result = %+v", res)
	}
	if cfg.CurrentContext != "ctx-a" {
		t.Fatalf("current-context = %q, want it kept", cfg.CurrentContext)
	}
	// The save backed the previous file up, as every structural change does.
	backupDir := filepath.Join(filepath.Dir(m.Path), backupDirname)
	if entries, err := os.ReadDir(backupDir); err != nil || len(entries) != 1 {
		t.Fatalf("want 1 backup, got %d (err %v)", len(entries), err)
	}
}

func TestReplaceContextTakesPastedNames(t *testing.T) {
	m := newTestManager(t)
	if _, err := m.Import(sampleA, ConflictRename); err != nil {
		t.Fatal(err)
	}
	res, err := m.ReplaceContext("ctx-a", sampleB)
	if err != nil {
		t.Fatal(err)
	}
	cfg, _ := m.Load()
	// The context keeps its name and takes the pasted entries under theirs.
	ctx := cfg.Contexts["ctx-a"]
	if ctx == nil || ctx.Cluster != "cluster-b" || ctx.AuthInfo != "user-b" || ctx.Namespace != "ns-b" {
		t.Fatalf("context = %+v", ctx)
	}
	if len(cfg.Contexts) != 1 || cfg.Contexts["ctx-b"] != nil {
		t.Fatalf("contexts = %+v", cfg.Contexts)
	}
	// The entries only ctx-a used are gone; nothing references them now.
	if cfg.Clusters["cluster-a"] != nil || cfg.AuthInfos["user-a"] != nil {
		t.Fatalf("orphan entries kept: %+v %+v", cfg.Clusters, cfg.AuthInfos)
	}
	if cfg.Clusters["cluster-b"] == nil || cfg.AuthInfos["user-b"].Token != "token-b" {
		t.Fatalf("pasted entries missing: %+v %+v", cfg.Clusters, cfg.AuthInfos)
	}
	if res.Cluster != "cluster-b" || res.AuthInfo != "user-b" ||
		!reflect.DeepEqual(res.RemovedClusters, []string{"cluster-a"}) || !reflect.DeepEqual(res.RemovedAuths, []string{"user-a"}) {
		t.Fatalf("result = %+v", res)
	}
}

func TestReplaceContextKeepsSharedEntries(t *testing.T) {
	m := newTestManager(t)
	if _, err := m.Import(sampleShared, ConflictRename); err != nil {
		t.Fatal(err)
	}
	// cluster-a is shared with ctx-b and the pasted one differs, so it is
	// saved aside; user-a is ctx-a's alone and is overwritten in place.
	res, err := m.ReplaceContext("ctx-a", sampleConflictA)
	if err != nil {
		t.Fatal(err)
	}
	cfg, _ := m.Load()
	if ctx := cfg.Contexts["ctx-a"]; ctx == nil || ctx.Cluster != "cluster-a-1" || ctx.AuthInfo != "user-a" {
		t.Fatalf("ctx-a = %+v", ctx)
	}
	if ctx := cfg.Contexts["ctx-b"]; ctx == nil || ctx.Cluster != "cluster-a" {
		t.Fatalf("ctx-b was repointed: %+v", ctx)
	}
	if c := cfg.Clusters["cluster-a"]; c == nil || c.Server != "https://1.2.3.4:6443" {
		t.Fatalf("shared cluster was modified: %+v", c)
	}
	if c := cfg.Clusters["cluster-a-1"]; c == nil || c.Server != "https://9.9.9.9:6443" {
		t.Fatalf("new cluster = %+v", c)
	}
	if a := cfg.AuthInfos["user-a"]; a == nil || a.Token != "token-changed" {
		t.Fatalf("user-a = %+v", a)
	}
	if len(cfg.Clusters) != 2 || len(cfg.AuthInfos) != 2 {
		t.Fatalf("entries = %+v %+v", cfg.Clusters, cfg.AuthInfos)
	}
	if res.RenamedCluster != "cluster-a" || res.RenamedAuth != "" || res.RemovedClusters != nil {
		t.Fatalf("result = %+v", res)
	}

	// Saving again reuses that name rather than piling up cluster-a-2, -3…
	res, err = m.ReplaceContext("ctx-a", strings.ReplaceAll(sampleConflictA, "9.9.9.9", "7.7.7.7"))
	if err != nil {
		t.Fatal(err)
	}
	cfg, _ = m.Load()
	if ctx := cfg.Contexts["ctx-a"]; ctx == nil || ctx.Cluster != "cluster-a-1" {
		t.Fatalf("ctx-a after second save = %+v", ctx)
	}
	if c := cfg.Clusters["cluster-a-1"]; c == nil || c.Server != "https://7.7.7.7:6443" || cfg.Clusters["cluster-a-2"] != nil {
		t.Fatalf("clusters after second save = %+v", cfg.Clusters)
	}
	if res.Cluster != "cluster-a-1" {
		t.Fatalf("result = %+v", res)
	}

	// A pasted cluster identical to the shared one is used as it is, on a
	// fresh file: importing over the renamed entries above would itself
	// rename them again.
	m = newTestManager(t)
	if _, err := m.Import(sampleShared, ConflictRename); err != nil {
		t.Fatal(err)
	}
	res, err = m.ReplaceContext("ctx-a", sampleSharedUserChange)
	if err != nil {
		t.Fatal(err)
	}
	cfg, _ = m.Load()
	if ctx := cfg.Contexts["ctx-a"]; ctx == nil || ctx.Cluster != "cluster-a" || len(cfg.Clusters) != 1 {
		t.Fatalf("identical shared cluster was duplicated: %+v %+v", ctx, cfg.Clusters)
	}
	if res.RenamedCluster != "" {
		t.Fatalf("result = %+v", res)
	}
	if a := cfg.AuthInfos["user-a"]; a == nil || a.Token != "token-changed" {
		t.Fatalf("user-a = %+v", a)
	}
}

func TestReplaceContextRejects(t *testing.T) {
	m := newTestManager(t)
	if _, err := m.Import(sampleA, ConflictRename); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(m.Path)
	if _, err := m.ReplaceContext("nope", sampleB); err == nil || !strings.Contains(err.Error(), "不存在") {
		t.Fatalf("missing context: got %v", err)
	}
	for _, content := range []string{"", "not: [valid: kubeconfig", sampleInsecureWithCA, strings.Replace(sampleMulti, "current-context: ctx-c", "", 1)} {
		if _, err := m.ReplaceContext("ctx-a", content); err == nil {
			t.Fatalf("content %q: expected an error", content)
		}
	}
	// None of the rejected saves touched the file or made a backup.
	after, _ := os.ReadFile(m.Path)
	if string(after) != string(before) {
		t.Fatal("a rejected save changed the file")
	}
	if entries, err := os.ReadDir(filepath.Join(filepath.Dir(m.Path), backupDirname)); err == nil && len(entries) > 0 {
		t.Fatalf("a rejected save made a backup: %d entries", len(entries))
	}
}
