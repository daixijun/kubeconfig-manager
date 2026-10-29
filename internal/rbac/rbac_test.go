package rbac

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	authenticationv1 "k8s.io/api/authentication/v1"
	corev1 "k8s.io/api/core/v1"
	rbacv1 "k8s.io/api/rbac/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/kubernetes/fake"
	ktesting "k8s.io/client-go/testing"
	"k8s.io/client-go/tools/clientcmd"
	"k8s.io/client-go/tools/clientcmd/api"
)

func newTestClient(objects ...runtime.Object) *Client {
	return &Client{
		clientset:    fake.NewSimpleClientset(objects...),
		pollCount:    2,
		pollInterval: time.Millisecond,
	}
}

func TestEnsureServiceAccountIdempotent(t *testing.T) {
	ctx := context.Background()
	client := newTestClient()

	created, err := client.ensureServiceAccount(ctx, "default", "alice")
	if err != nil || !created {
		t.Fatalf("first call: created=%v err=%v", created, err)
	}
	created, err = client.ensureServiceAccount(ctx, "default", "alice")
	if err != nil || created {
		t.Fatalf("second call should reuse: created=%v err=%v", created, err)
	}
	sa, err := client.clientset.CoreV1().ServiceAccounts("default").Get(ctx, "alice", metav1.GetOptions{})
	if err != nil || sa.Name != "alice" {
		t.Fatalf("ServiceAccount missing after ensure: %v", err)
	}
}

func TestEnsureRoleUpsertsRules(t *testing.T) {
	ctx := context.Background()
	client := newTestClient()

	ruleA := []rbacv1.PolicyRule{{Verbs: []string{"get"}, Resources: []string{"pods"}}}
	ruleB := []rbacv1.PolicyRule{{Verbs: []string{"*"}, Resources: []string{"*"}}}

	created, err := client.ensureRoleObject(ctx, "default", "dev-role", ruleA)
	if err != nil || !created {
		t.Fatalf("create: created=%v err=%v", created, err)
	}
	created, err = client.ensureRoleObject(ctx, "default", "dev-role", ruleB)
	if err != nil || created {
		t.Fatalf("update should not report created: created=%v err=%v", created, err)
	}
	role, err := client.clientset.RbacV1().Roles("default").Get(ctx, "dev-role", metav1.GetOptions{})
	if err != nil || len(role.Rules) != 1 || role.Rules[0].Verbs[0] != "*" {
		t.Fatalf("rules not updated: %v %+v", err, role.Rules)
	}
}

func TestEnsureBindingSuffixOnConflict(t *testing.T) {
	ctx := context.Background()
	// A binding with the preferred name already exists but points elsewhere.
	client := newTestClient(&rbacv1.RoleBinding{
		ObjectMeta: metav1.ObjectMeta{Name: "alice-view", Namespace: "default"},
		RoleRef:    rbacv1.RoleRef{Kind: "ClusterRole", Name: "admin"},
		Subjects:   []rbacv1.Subject{{Kind: "ServiceAccount", Namespace: "default", Name: "alice"}},
	})

	p := CreateParams{
		Namespace: "default", Username: "alice",
		RoleMode: RoleModeBuiltin, RoleName: "view",
		CredentialType: CredentialServiceAccount,
	}
	name, created, err := client.ensureBinding(ctx, p, clusterRoleRef("view"))
	if err != nil || !created {
		t.Fatalf("ensureBinding: created=%v err=%v", created, err)
	}
	if name != "alice-view-2" {
		t.Fatalf("expected suffixed name alice-view-2, got %q", name)
	}

	// Re-running with the same roleRef now reuses the suffixed binding.
	name, created, err = client.ensureBinding(ctx, p, clusterRoleRef("view"))
	if err != nil || created || name != "alice-view-2" {
		t.Fatalf("idempotent re-run: name=%q created=%v err=%v", name, created, err)
	}
}

func TestEnsureBindingSubjectKinds(t *testing.T) {
	ctx := context.Background()
	saClient := newTestClient()
	p := CreateParams{Namespace: "ns1", Username: "svc", RoleName: "view",
		CredentialType: CredentialServiceAccount, Scope: ScopeNamespace}
	_, _, err := saClient.ensureBinding(ctx, p, clusterRoleRef("view"))
	if err != nil {
		t.Fatal(err)
	}
	rb, err := saClient.clientset.RbacV1().RoleBindings("ns1").Get(ctx, "svc-view", metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if rb.Subjects[0].Kind != rbacv1.ServiceAccountKind || rb.Subjects[0].Namespace != "ns1" {
		t.Fatalf("SA subject wrong: %+v", rb.Subjects[0])
	}

	userClient := newTestClient()
	p2 := CreateParams{Username: "bob@example.com", RoleName: "admin",
		CredentialType: CredentialCertificate, Scope: ScopeCluster}
	_, _, err = userClient.ensureBinding(ctx, p2, clusterRoleRef("admin"))
	if err != nil {
		t.Fatal(err)
	}
	crb, err := userClient.clientset.RbacV1().ClusterRoleBindings().Get(ctx, sanitizeDNS("bob@example.com-admin", 253), metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if crb.Subjects[0].Kind != rbacv1.UserKind || crb.Subjects[0].Name != "bob@example.com" {
		t.Fatalf("User subject wrong: %+v", crb.Subjects[0])
	}
}

func TestSecretTokenReusesExisting(t *testing.T) {
	ctx := context.Background()
	client := newTestClient(&corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Name: "alice-token", Namespace: "default"},
		Type:       corev1.SecretTypeServiceAccountToken,
		Data:       map[string][]byte{"token": []byte("long-lived-token")},
	})
	token, expiresAt, err := client.secretToken(ctx, "default", "alice")
	if err != nil || token != "long-lived-token" || expiresAt != "" {
		t.Fatalf("secretToken: token=%q expiresAt=%q err=%v", token, expiresAt, err)
	}
}

func TestSecretTokenCreatesAndTimesOut(t *testing.T) {
	ctx := context.Background()
	client := newTestClient()
	// The fake cluster has no token controller, so the freshly created
	// Secret never gains data and the bounded poll loop must give up.
	_, _, err := client.secretToken(ctx, "default", "alice")
	if err == nil || !strings.Contains(err.Error(), "超时") {
		t.Fatalf("expected poll timeout error, got %v", err)
	}
	secret, err := client.clientset.CoreV1().Secrets("default").Get(ctx, "alice-token", metav1.GetOptions{})
	if err != nil || secret.Type != corev1.SecretTypeServiceAccountToken {
		t.Fatalf("token Secret not created: %v", err)
	}
	if secret.Annotations[corev1.ServiceAccountNameKey] != "alice" {
		t.Fatalf("SA annotation missing: %+v", secret.Annotations)
	}
}

func TestTokenRequest(t *testing.T) {
	ctx := context.Background()
	client := newTestClient()
	expiry := time.Now().Add(24 * time.Hour).UTC().Truncate(time.Second)
	client.clientset.(*fake.Clientset).PrependReactor("create", "serviceaccounts",
		func(action ktesting.Action) (bool, runtime.Object, error) {
			if action.GetSubresource() != "token" {
				return false, nil, nil
			}
			return true, &authenticationv1.TokenRequest{
				Status: authenticationv1.TokenRequestStatus{
					Token:               "short-lived",
					ExpirationTimestamp: metav1.NewTime(expiry),
				},
			}, nil
		})

	token, expiresAt, err := client.serviceAccountToken(ctx, "default", "alice", 3600)
	if err != nil || token != "short-lived" {
		t.Fatalf("tokenRequest: token=%q err=%v", token, err)
	}
	if expiresAt != expiry.Format(time.RFC3339) {
		t.Fatalf("expiresAt=%q want %q", expiresAt, expiry.Format(time.RFC3339))
	}
}

func testCA(t *testing.T) (certPEM, keyPEM string) {
	t.Helper()
	caKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template := x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "test-ca"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(24 * time.Hour),
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageDigitalSignature,
		BasicConstraintsValid: true,
		IsCA:                  true,
	}
	der, err := x509.CreateCertificate(rand.Reader, &template, &template, &caKey.PublicKey, caKey)
	if err != nil {
		t.Fatal(err)
	}
	keyDER, err := x509.MarshalPKCS8PrivateKey(caKey)
	if err != nil {
		t.Fatal(err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})),
		string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER}))
}

func TestSignClientCert(t *testing.T) {
	caCertPEM, caKeyPEM := testCA(t)
	notAfter := time.Now().Add(2 * time.Hour)

	certPEM, keyPEM, effective, err := SignClientCert(caCertPEM, caKeyPEM, "bob@example.com",
		[]string{"platform-team"}, notAfter)
	if err != nil {
		t.Fatal(err)
	}

	block, _ := pem.Decode([]byte(certPEM))
	if block == nil {
		t.Fatal("cert PEM invalid")
	}
	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		t.Fatal(err)
	}
	if cert.Subject.CommonName != "bob@example.com" || cert.Subject.Organization[0] != "platform-team" {
		t.Fatalf("subject wrong: %+v", cert.Subject)
	}
	if !effective.Equal(notAfter.Truncate(time.Second)) && effective.Sub(notAfter) > time.Second {
		t.Fatalf("effective expiry %v differs from requested %v", effective, notAfter)
	}

	caBlock, _ := pem.Decode([]byte(caCertPEM))
	caCert, _ := x509.ParseCertificate(caBlock.Bytes)
	pool := x509.NewCertPool()
	pool.AddCert(caCert)
	if _, err := cert.Verify(x509.VerifyOptions{
		Roots:     pool,
		KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth},
		CurrentTime: time.Now().Add(time.Hour),
	}); err != nil {
		t.Fatalf("certificate does not verify against CA: %v", err)
	}

	// The private key must match the certificate's public key.
	keyBlock, _ := pem.Decode([]byte(keyPEM))
	parsed, err := x509.ParsePKCS8PrivateKey(keyBlock.Bytes)
	if err != nil {
		t.Fatal(err)
	}
	if pub, ok := parsed.(*ecdsa.PrivateKey); !ok || pub.PublicKey.X.Cmp(cert.PublicKey.(*ecdsa.PublicKey).X) != 0 {
		t.Fatal("private key does not match certificate public key")
	}

	// Requested expiry beyond the CA's own NotAfter gets clamped.
	_, _, clamped, err := SignClientCert(caCertPEM, caKeyPEM, "bob", nil, time.Now().Add(100*24*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	caNotAfter := time.Unix(caCert.NotAfter.Unix(), 0).UTC()
	if !clamped.Equal(caNotAfter) {
		t.Fatalf("expiry not clamped to CA: %v vs %v", clamped, caNotAfter)
	}
}

const sampleKubeconfig = `apiVersion: v1
kind: Config
clusters:
- name: prod
  cluster:
    server: https://prod.example.com:6443
    insecure-skip-tls-verify: true
contexts:
- name: prod-ctx
  context:
    cluster: prod
    user: admin
    namespace: ops
current-context: prod-ctx
users:
- name: admin
  user:
    token: admintoken
`

func writeTempKubeconfig(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestBuildKubeconfig(t *testing.T) {
	path := writeTempKubeconfig(t, sampleKubeconfig)
	authInfo := &api.AuthInfo{Token: "newtoken"}
	yamlText, contextName, err := buildKubeconfig(path, "prod-ctx", CreateParams{
		Namespace: "team-a",
		Username:  "alice",
	}, authInfo)
	if err != nil {
		t.Fatal(err)
	}
	if contextName != "alice@prod-ctx" {
		t.Fatalf("context name %q", contextName)
	}
	cfg, err := clientcmd.Load([]byte(yamlText))
	if err != nil {
		t.Fatal(err)
	}
	cluster := cfg.Clusters["prod"]
	if cluster == nil || cluster.Server != "https://prod.example.com:6443" || !cluster.InsecureSkipTLSVerify {
		t.Fatalf("cluster not copied: %+v", cluster)
	}
	if cfg.AuthInfos["alice"] == nil || cfg.AuthInfos["alice"].Token != "newtoken" {
		t.Fatalf("authinfo wrong: %+v", cfg.AuthInfos["alice"])
	}
	ctx := cfg.Contexts["alice@prod-ctx"]
	if ctx == nil || ctx.Namespace != "team-a" || ctx.AuthInfo != "alice" {
		t.Fatalf("context wrong: %+v", ctx)
	}
	if cfg.CurrentContext != "alice@prod-ctx" {
		t.Fatalf("current-context %q", cfg.CurrentContext)
	}
}

func TestBuildKubeconfigUnknownContext(t *testing.T) {
	path := writeTempKubeconfig(t, sampleKubeconfig)
	_, _, err := buildKubeconfig(path, "missing", CreateParams{Username: "alice"}, &api.AuthInfo{Token: "t"})
	if err == nil || !strings.Contains(err.Error(), "不存在") {
		t.Fatalf("expected missing-context error, got %v", err)
	}
}

func TestListUsers(t *testing.T) {
	ctx := context.Background()
	client := newTestClient(
		&corev1.ServiceAccount{ObjectMeta: metav1.ObjectMeta{Name: "alice", Namespace: "ns1"}},
		&corev1.ServiceAccount{ObjectMeta: metav1.ObjectMeta{Name: "bob", Namespace: "ns1"}},
		&rbacv1.RoleBinding{
			ObjectMeta: metav1.ObjectMeta{Name: "alice-view", Namespace: "ns1"},
			RoleRef:    rbacv1.RoleRef{Kind: "ClusterRole", Name: "view"},
			Subjects:   []rbacv1.Subject{{Kind: "ServiceAccount", Namespace: "ns1", Name: "alice"}},
		},
		&rbacv1.RoleBinding{
			ObjectMeta: metav1.ObjectMeta{Name: "other-ns", Namespace: "ns1"},
			RoleRef:    rbacv1.RoleRef{Kind: "ClusterRole", Name: "edit"},
			Subjects:   []rbacv1.Subject{{Kind: "ServiceAccount", Namespace: "other-ns", Name: "alice"}},
		},
		&rbacv1.ClusterRoleBinding{
			ObjectMeta: metav1.ObjectMeta{Name: "cert-bob-admin"},
			RoleRef:    rbacv1.RoleRef{Kind: "ClusterRole", Name: "cluster-admin"},
			Subjects:   []rbacv1.Subject{{Kind: "User", Name: "cert-bob"}},
		},
	)
	users, err := listUsers(ctx, client, "ns1")
	if err != nil {
		t.Fatal(err)
	}
	if len(users) != 3 {
		t.Fatalf("want 3 users, got %d: %+v", len(users), users)
	}
	byName := map[string]UserSummary{}
	for _, u := range users {
		byName[u.Name+"/"+u.Kind] = u
	}
	alice := byName["alice/ServiceAccount"]
	if len(alice.Roles) != 1 || alice.Roles[0].Role != "view" || alice.Roles[0].Scope != ScopeNamespace {
		t.Fatalf("alice roles wrong: %+v", alice.Roles)
	}
	if len(byName["bob/ServiceAccount"].Roles) != 0 {
		t.Fatalf("bob should have no roles: %+v", byName["bob/ServiceAccount"].Roles)
	}
	certBob := byName["cert-bob/User"]
	if len(certBob.Roles) != 1 || certBob.Roles[0].Scope != ScopeCluster || certBob.CreationTime != "" {
		t.Fatalf("cert-bob wrong: %+v", certBob)
	}
}

func TestDeleteUserCascades(t *testing.T) {
	ctx := context.Background()
	client := newTestClient(
		&corev1.ServiceAccount{ObjectMeta: metav1.ObjectMeta{Name: "alice", Namespace: "ns1"}},
		&corev1.Secret{ObjectMeta: metav1.ObjectMeta{Name: "alice-token", Namespace: "ns1"},
			Type: corev1.SecretTypeServiceAccountToken},
		&rbacv1.RoleBinding{
			ObjectMeta: metav1.ObjectMeta{Name: "alice-view", Namespace: "ns1"},
			RoleRef:    rbacv1.RoleRef{Kind: "ClusterRole", Name: "view"},
			Subjects:   []rbacv1.Subject{{Kind: "ServiceAccount", Namespace: "ns1", Name: "alice"}},
		},
		&rbacv1.ClusterRoleBinding{
			ObjectMeta: metav1.ObjectMeta{Name: "alice-admin"},
			RoleRef:    rbacv1.RoleRef{Kind: "ClusterRole", Name: "admin"},
			Subjects:   []rbacv1.Subject{{Kind: "ServiceAccount", Namespace: "ns1", Name: "alice"}},
		},
		&rbacv1.ClusterRoleBinding{
			ObjectMeta: metav1.ObjectMeta{Name: "keep-me"},
			RoleRef:    rbacv1.RoleRef{Kind: "ClusterRole", Name: "admin"},
			Subjects:   []rbacv1.Subject{{Kind: "User", Name: "someone-else"}},
		},
	)

	if err := deleteUser(ctx, client, "ns1", "alice", KindServiceAccount); err != nil {
		t.Fatal(err)
	}
	if _, err := client.clientset.CoreV1().ServiceAccounts("ns1").Get(ctx, "alice", metav1.GetOptions{}); err == nil {
		t.Fatal("ServiceAccount still exists")
	}
	if _, err := client.clientset.CoreV1().Secrets("ns1").Get(ctx, "alice-token", metav1.GetOptions{}); err == nil {
		t.Fatal("token Secret still exists")
	}
	if _, err := client.clientset.RbacV1().RoleBindings("ns1").Get(ctx, "alice-view", metav1.GetOptions{}); err == nil {
		t.Fatal("RoleBinding still exists")
	}
	if _, err := client.clientset.RbacV1().ClusterRoleBindings().Get(ctx, "alice-admin", metav1.GetOptions{}); err == nil {
		t.Fatal("ClusterRoleBinding still exists")
	}
	if _, err := client.clientset.RbacV1().ClusterRoleBindings().Get(ctx, "keep-me", metav1.GetOptions{}); err != nil {
		t.Fatalf("unrelated binding was deleted: %v", err)
	}

	// Cert user deletion removes only its bindings.
	certClient := newTestClient(
		&rbacv1.ClusterRoleBinding{
			ObjectMeta: metav1.ObjectMeta{Name: "cert-bob-admin"},
			RoleRef:    rbacv1.RoleRef{Kind: "ClusterRole", Name: "admin"},
			Subjects:   []rbacv1.Subject{{Kind: "User", Name: "cert-bob"}},
		},
	)
	if err := deleteUser(ctx, certClient, "ns1", "cert-bob", KindUser); err != nil {
		t.Fatal(err)
	}
	if _, err := certClient.clientset.RbacV1().ClusterRoleBindings().Get(ctx, "cert-bob-admin", metav1.GetOptions{}); err == nil {
		t.Fatal("cert user binding still exists")
	}

	// The default ServiceAccount is protected.
	if err := deleteUser(ctx, newTestClient(), "ns1", "default", KindServiceAccount); err == nil {
		t.Fatal("deleting the default SA must fail")
	}
}

func TestCreateUserEndToEnd(t *testing.T) {
	ctx := context.Background()
	path := writeTempKubeconfig(t, sampleKubeconfig)
	// Pre-seed the SA and a filled token Secret so the flow avoids the
	// token-controller poll loop (the fake cluster has none).
	client := newTestClient(
		&corev1.ServiceAccount{ObjectMeta: metav1.ObjectMeta{Name: "alice", Namespace: "default"}},
		&corev1.Secret{
			ObjectMeta: metav1.ObjectMeta{Name: "alice-token", Namespace: "default"},
			Type:       corev1.SecretTypeServiceAccountToken,
			Data:       map[string][]byte{"token": []byte("alice-token-value")},
		},
	)

	result, err := createUserWith(ctx, client, path, CreateParams{
		ContextName:    "prod-ctx",
		Username:       "alice",
		CredentialType: CredentialServiceAccount,
		Scope:          ScopeNamespace,
		RoleMode:       RoleModeCustom,
		RoleName:       "pod-reader",
		CustomRules:    []PolicyRule{{ApiGroups: []string{""}, Resources: []string{"pods"}, Verbs: []string{"get", "list"}}},
	})
	if err != nil {
		t.Fatal(err)
	}

	if result.ContextName != "alice@prod-ctx" || result.ExpiresAt != "" {
		t.Fatalf("result meta wrong: %+v", result)
	}
	cfg, err := clientcmd.Load([]byte(result.Kubeconfig))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.AuthInfos["alice"] == nil || cfg.AuthInfos["alice"].Token != "alice-token-value" {
		t.Fatalf("kubeconfig token wrong: %+v", cfg.AuthInfos["alice"])
	}

	role, err := client.clientset.RbacV1().Roles("default").Get(ctx, "pod-reader", metav1.GetOptions{})
	if err != nil || len(role.Rules) != 1 {
		t.Fatalf("custom Role not created: %v", err)
	}
	rb, err := client.clientset.RbacV1().RoleBindings("default").Get(ctx, "alice-pod-reader", metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if rb.RoleRef.Kind != "Role" || rb.Subjects[0].Kind != rbacv1.ServiceAccountKind {
		t.Fatalf("binding wrong: %+v", rb)
	}
	joined := strings.Join(result.Created, "\n")
	// The SA was pre-seeded, so it must be reused silently, not re-reported.
	if strings.Contains(joined, "ServiceAccount default/alice") {
		t.Fatalf("reused ServiceAccount was reported as created:\n%s", joined)
	}
	for _, want := range []string{"Role default/pod-reader", "RoleBinding default/alice-pod-reader", "永不过期"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("summary missing %q:\n%s", want, joined)
		}
	}
}

func TestCreateUserValidation(t *testing.T) {
	cases := []struct {
		name   string
		params CreateParams
		want   string
	}{
		{"bad sa name", CreateParams{ContextName: "c", Username: "Bad_Name", CredentialType: CredentialServiceAccount}, "ServiceAccount 用户名"},
		{"missing ca", CreateParams{ContextName: "c", Username: "bob", CredentialType: CredentialCertificate}, "CA 证书"},
		{"short token expiry", CreateParams{ContextName: "c", Username: "bob", CredentialType: CredentialServiceAccount, ExpirySeconds: 60}, "600"},
		{"unknown builtin", CreateParams{ContextName: "c", Username: "bob", RoleName: "superuser"}, "内置角色"},
		{"custom without rules", CreateParams{ContextName: "c", Username: "bob", RoleMode: RoleModeCustom, RoleName: "r"}, "至少一条规则"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tc.params.applyDefaults()
			err := tc.params.validate()
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("want error containing %q, got %v", tc.want, err)
			}
		})
	}
}

func TestSanitizeDNS(t *testing.T) {
	cases := map[string]string{
		"Bob.Case_01": "bob.case-01",
		"//weird//":   "weird",
		"":            "user",
	}
	for in, want := range cases {
		if got := sanitizeDNS(in, 253); got != want {
			t.Fatalf("sanitizeDNS(%q) = %q, want %q", in, got, want)
		}
	}
	if got := sanitizeDNS(strings.Repeat("a", 300), 63); len(got) > 63 {
		t.Fatalf("length limit not enforced: %d", len(got))
	}
}
