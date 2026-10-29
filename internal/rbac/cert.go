package rbac

import (
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"fmt"
	"math/big"
	"time"
)

// SignClientCert issues a client certificate for username, signed by the
// cluster CA. groups become the certificate O fields, which the API server
// maps to RBAC group subjects. The returned expiry is the effective one after
// clamping to the CA's own validity.
func SignClientCert(caCertPEM, caKeyPEM, username string, groups []string, notAfter time.Time) (certPEM, keyPEM string, effective time.Time, err error) {
	caCert, err := parseCACert(caCertPEM)
	if err != nil {
		return "", "", time.Time{}, err
	}
	caKey, err := parseCAPrivateKey(caKeyPEM)
	if err != nil {
		return "", "", time.Time{}, err
	}
	if !caCert.IsCA {
		return "", "", time.Time{}, fmt.Errorf("提供的证书不是 CA 证书")
	}

	if notAfter.IsZero() || notAfter.After(caCert.NotAfter) {
		notAfter = caCert.NotAfter
	}
	if !notAfter.After(time.Now()) {
		return "", "", time.Time{}, fmt.Errorf("CA 证书已过期（有效期至 %s），无法签发用户证书", caCert.NotAfter.Format(time.DateOnly))
	}

	userKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return "", "", time.Time{}, fmt.Errorf("生成用户私钥失败: %w", err)
	}

	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if err != nil {
		return "", "", time.Time{}, fmt.Errorf("生成证书序列号失败: %w", err)
	}
	template := x509.Certificate{
		SerialNumber: serial,
		Subject: pkix.Name{
			CommonName:   username,
			Organization: groups,
		},
		NotBefore:   time.Now().Add(-5 * time.Minute),
		NotAfter:    notAfter,
		KeyUsage:    x509.KeyUsageDigitalSignature,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, &template, caCert, &userKey.PublicKey, caKey)
	if err != nil {
		return "", "", time.Time{}, fmt.Errorf("签发客户端证书失败: %w", err)
	}
	keyDER, err := x509.MarshalPKCS8PrivateKey(userKey)
	if err != nil {
		return "", "", time.Time{}, fmt.Errorf("编码用户私钥失败: %w", err)
	}
	certOut := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyOut := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER})
	return string(certOut), string(keyOut), notAfter, nil
}

func parseCACert(pemText string) (*x509.Certificate, error) {
	block, _ := pem.Decode([]byte(pemText))
	if block == nil {
		return nil, fmt.Errorf("无法解析 CA 证书：不是合法的 PEM 内容")
	}
	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("解析 CA 证书失败: %w", err)
	}
	return cert, nil
}

func parseCAPrivateKey(pemText string) (crypto.Signer, error) {
	block, _ := pem.Decode([]byte(pemText))
	if block == nil {
		return nil, fmt.Errorf("无法解析 CA 私钥：不是合法的 PEM 内容")
	}
	key, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		if k, e := x509.ParsePKCS1PrivateKey(block.Bytes); e == nil {
			key = k
		} else if k, e := x509.ParseECPrivateKey(block.Bytes); e == nil {
			key = k
		} else {
			return nil, fmt.Errorf("解析 CA 私钥失败（不支持加密私钥）: %w", err)
		}
	}
	signer, ok := key.(crypto.Signer)
	if !ok {
		return nil, fmt.Errorf("CA 私钥类型不支持签名")
	}
	return signer, nil
}
