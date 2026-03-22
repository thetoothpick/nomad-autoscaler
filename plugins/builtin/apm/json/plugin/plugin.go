// Copyright IBM Corp. 2025
// SPDX-License-Identifier: MPL-2.0

package plugin

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	hclog "github.com/hashicorp/go-hclog"
	"github.com/hashicorp/nomad-autoscaler/plugins"
	"github.com/hashicorp/nomad-autoscaler/plugins/apm"
	"github.com/hashicorp/nomad-autoscaler/plugins/base"
	"github.com/hashicorp/nomad-autoscaler/sdk"
	"github.com/tidwall/gjson"
)

const (
	// pluginName is the name of the plugin
	pluginName = "json"

	// configKeyUrl is the configuration key for the URL.
	configKeyUrl = "url"

	// configKeyMethod is the configuration key for the HTTP method.
	configKeyMethod = "method"

	// configKeyBasicAuthUser and configKeyBasicAuthPassword are the
	// configuration keys used for basic auth.
	configKeyBasicAuthUser     = "basic_auth_user"
	configKeyBasicAuthPassword = "basic_auth_password"

	// configKeyHeadersPrefix is the prefix used for HTTP headers.
	configKeyHeadersPrefix = "header_"

	// configKeyCACert is the path to the CA certificate.
	configKeyCACert = "ca_cert"

	// configKeySkipVerify indicates whether to skip TLS verification.
	configKeySkipVerify = "skip_verify"
)

var (
	PluginID = plugins.PluginID{
		Name:       pluginName,
		PluginType: sdk.PluginTypeAPM,
	}

	PluginConfig = &plugins.InternalPluginConfig{
		Factory: func(l hclog.Logger) interface{} { return NewJSONPlugin(l) },
	}

	pluginInfo = &base.PluginInfo{
		Name:       pluginName,
		PluginType: sdk.PluginTypeAPM,
	}
)

type APMPlugin struct {
	httpClient *http.Client
	config     map[string]string
	logger     hclog.Logger
}

func NewJSONPlugin(log hclog.Logger) apm.APM {
	return &APMPlugin{
		logger: log,
	}
}

func (a *APMPlugin) SetConfig(config map[string]string) error {
	a.config = config

	url, ok := a.config[configKeyUrl]
	if !ok || url == "" {
		return fmt.Errorf("%q config value cannot be empty", configKeyUrl)
	}

	tlsConfig, err := generateTLSConfig(config)
	if err != nil {
		return fmt.Errorf("failed to parse TLS configuration: %v", err)
	}

	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.TLSClientConfig = tlsConfig

	a.httpClient = &http.Client{
		Transport: transport,
		Timeout:   10 * time.Second,
	}

	return nil
}

func (a *APMPlugin) PluginInfo() (*base.PluginInfo, error) {
	return pluginInfo, nil
}

func (a *APMPlugin) Query(q string, r sdk.TimeRange) (sdk.TimestampedMetrics, error) {
	m, err := a.QueryMultiple(q, r)
	if err != nil {
		return nil, err
	}

	switch len(m) {
	case 0:
		return sdk.TimestampedMetrics{}, nil
	case 1:
		return m[0], nil
	default:
		return nil, fmt.Errorf("query returned %d metric streams, only 1 is expected", len(m))
	}
}

func (a *APMPlugin) QueryMultiple(q string, r sdk.TimeRange) ([]sdk.TimestampedMetrics, error) {
	a.logger.Debug("querying JSON endpoint", "query", q, "range", r)

	method := a.config[configKeyMethod]
	if method == "" {
		method = http.MethodGet
	}

	req, err := http.NewRequestWithContext(context.Background(), method, a.config[configKeyUrl], nil)
	if err != nil {
		return nil, fmt.Errorf("failed to create request: %v", err)
	}

	// Add custom headers
	for k, v := range a.config {
		if strings.HasPrefix(k, configKeyHeadersPrefix) {
			header := strings.TrimPrefix(k, configKeyHeadersPrefix)
			req.Header.Add(header, v)
		}
	}

	// Add basic auth
	user := a.config[configKeyBasicAuthUser]
	pass := a.config[configKeyBasicAuthPassword]
	if (user != "" || pass != "") && req.Header.Get("Authorization") == "" {
		req.SetBasicAuth(user, pass)
	}

	resp, err := a.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("failed to perform request: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("unexpected status code: %d", resp.StatusCode)
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("failed to read response body: %v", err)
	}

	result := gjson.GetBytes(body, q)
	if !result.Exists() {
		return nil, fmt.Errorf("query %q did not match any value in the response", q)
	}

	var metrics sdk.TimestampedMetrics
	now := time.Now()

	if result.IsArray() {
		for _, item := range result.Array() {
			val := item.Float()
			metrics = append(metrics, sdk.TimestampedMetric{
				Timestamp: now,
				Value:     val,
			})
		}
	} else {
		metrics = append(metrics, sdk.TimestampedMetric{
			Timestamp: now,
			Value:     result.Float(),
		})
	}

	return []sdk.TimestampedMetrics{metrics}, nil
}

func generateTLSConfig(config map[string]string) (*tls.Config, error) {
	tlsConfig := &tls.Config{}

	caCertPath := config[configKeyCACert]
	if caCertPath != "" {
		caCert, err := os.ReadFile(caCertPath)
		if err != nil {
			return nil, fmt.Errorf("failed to load CA certificate %s: %v", caCertPath, err)
		}

		block, _ := pem.Decode(caCert)
		if block == nil {
			return nil, fmt.Errorf("failed to decode CA certificate %s", caCertPath)
		}

		cert, err := x509.ParseCertificate(block.Bytes)
		if err != nil {
			return nil, fmt.Errorf("failed to parse CA certificate %s: %v", caCertPath, err)
		}

		caCertPool := x509.NewCertPool()
		caCertPool.AddCert(cert)
		tlsConfig.RootCAs = caCertPool
	}

	if config[configKeySkipVerify] == "true" {
		tlsConfig.InsecureSkipVerify = true
	}

	return tlsConfig, nil
}
