package sink

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"

	"github.com/kubeshop/botkube/pkg/config"
)

func TestElasticsearchVersion(t *testing.T) {
	type versions struct {
		clusterVersion       string
		expectedMajorVersion int
		err                  error
	}

	tests := []versions{
		{clusterVersion: "8.10.2", expectedMajorVersion: 8, err: nil},
		{clusterVersion: "7.2", expectedMajorVersion: 7, err: nil},
		{clusterVersion: "6.0.2-dev", expectedMajorVersion: 6, err: nil},
		{clusterVersion: "", expectedMajorVersion: 0, err: errors.New("cluster version is not valid")},
	}

	for _, test := range tests {
		version, err := esMajorClusterVersion(test.clusterVersion)
		assert.Equal(t, test.expectedMajorVersion, version)
		assert.Equal(t, test.err, err)
	}
}

// testCA creates a throwaway CA and a server certificate for 127.0.0.1 signed
// by it, mirroring an Elasticsearch node with a private/self-signed CA.
func testCA(t *testing.T) (caPEM []byte, serverCert tls.Certificate) {
	t.Helper()

	caKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)

	caTmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "test-ca"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(time.Hour),
		IsCA:                  true,
		KeyUsage:              x509.KeyUsageCertSign,
		BasicConstraintsValid: true,
	}
	caDER, err := x509.CreateCertificate(rand.Reader, caTmpl, caTmpl, &caKey.PublicKey, caKey)
	require.NoError(t, err)
	caCert, err := x509.ParseCertificate(caDER)
	require.NoError(t, err)
	caPEM = pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: caDER})

	serverKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)

	serverTmpl := &x509.Certificate{
		SerialNumber: big.NewInt(2),
		Subject:      pkix.Name{CommonName: "127.0.0.1"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		IPAddresses:  []net.IP{net.ParseIP("127.0.0.1")},
	}
	serverDER, err := x509.CreateCertificate(rand.Reader, serverTmpl, caCert, &serverKey.PublicKey, caKey)
	require.NoError(t, err)

	keyDER, err := x509.MarshalECPrivateKey(serverKey)
	require.NoError(t, err)

	serverCert, err = tls.X509KeyPair(
		pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: serverDER}),
		pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER}),
	)
	require.NoError(t, err)

	return caPEM, serverCert
}

func TestHTTPClientWithTLS(t *testing.T) {
	caPEM, serverCert := testCA(t)

	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	server.TLS = &tls.Config{Certificates: []tls.Certificate{serverCert}}
	server.StartTLS()
	defer server.Close()

	t.Run("no TLS settings returns nil client", func(t *testing.T) {
		client, err := httpClientWithTLS(config.Elasticsearch{})
		require.NoError(t, err)
		assert.Nil(t, client)
	})

	t.Run("invalid CA certificate returns error", func(t *testing.T) {
		client, err := httpClientWithTLS(config.Elasticsearch{CACertificate: "not-a-pem-certificate"})
		require.Error(t, err)
		assert.Nil(t, client)
	})

	t.Run("custom CA verifies self-signed server", func(t *testing.T) {
		client, err := httpClientWithTLS(config.Elasticsearch{CACertificate: string(caPEM)})
		require.NoError(t, err)
		require.NotNil(t, client)

		resp, err := client.Get(server.URL) //nolint:noctx
		require.NoError(t, err)
		defer resp.Body.Close()
		assert.Equal(t, http.StatusOK, resp.StatusCode)
	})

	t.Run("default client fails against self-signed server", func(t *testing.T) {
		// Without the CA this is the "x509: certificate signed by unknown
		// authority" error reported in the issue.
		_, err := http.Get(server.URL) //nolint:noctx
		require.Error(t, err)
	})

	t.Run("skipTLSVerify verifies no certificate", func(t *testing.T) {
		client, err := httpClientWithTLS(config.Elasticsearch{SkipTLSVerify: true})
		require.NoError(t, err)
		require.NotNil(t, client)

		resp, err := client.Get(server.URL) //nolint:noctx
		require.NoError(t, err)
		defer resp.Body.Close()
		assert.Equal(t, http.StatusOK, resp.StatusCode)
	})
}

func TestElasticsearchCACertificateYAML(t *testing.T) {
	caPEM, _ := testCA(t)

	// Shape produced by the Helm chart (communications values rendered as YAML).
	indentedPEM := "  " + strings.ReplaceAll(strings.TrimSuffix(string(caPEM), "\n"), "\n", "\n  ")
	raw := "enabled: true\n" +
		"server: https://example.com:9200\n" +
		"caCertificate: |\n" +
		indentedPEM + "\n"

	var cfg config.Elasticsearch
	require.NoError(t, yaml.Unmarshal([]byte(raw), &cfg))
	assert.Equal(t, string(caPEM), cfg.CACertificate)

	// And the unmarshalled certificate is usable by the TLS client builder.
	client, err := httpClientWithTLS(cfg)
	require.NoError(t, err)
	assert.NotNil(t, client)
}
