// Copyright IBM Corp. 2025
// SPDX-License-Identifier: MPL-2.0

package plugin

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	hclog "github.com/hashicorp/go-hclog"
	"github.com/hashicorp/nomad-autoscaler/sdk"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAPMPlugin_SetConfig(t *testing.T) {
	testCases := []struct {
		name         string
		inputConfig  map[string]string
		expectOutput string
	}{
		{
			name:         "no required config parameters set",
			inputConfig:  map[string]string{},
			expectOutput: `"address" config value cannot be empty`,
		},
		{
			name: "required and valid config parameters set",
			inputConfig: map[string]string{
				"address": "http://127.0.0.1:9090",
			},
			expectOutput: "",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			apmPlugin := APMPlugin{logger: hclog.NewNullLogger()}

			err := apmPlugin.SetConfig(tc.inputConfig)
			if tc.expectOutput != "" {
				assert.Contains(t, err.Error(), tc.expectOutput)
			} else {
				assert.NoError(t, err)
				assert.NotNil(t, apmPlugin.httpClient)
			}
		})
	}
}

func TestAPMPlugin_Query(t *testing.T) {
	testCases := []struct {
		name            string
		responseBody    interface{}
		pluginConfig    map[string]string
		query           string
		validateRequest func(*testing.T, *http.Request)
		validateMetrics func(*testing.T, sdk.TimestampedMetrics, error)
	}{
		{
			name: "success simple value",
			responseBody: map[string]interface{}{
				"value": 42.5,
			},
			pluginConfig: map[string]string{
				"header_X-Test": "true",
			},
			query: "value",
			validateRequest: func(t *testing.T, r *http.Request) {
				assert.Equal(t, "true", r.Header.Get("X-Test"))
			},
			validateMetrics: func(t *testing.T, m sdk.TimestampedMetrics, err error) {
				require.NoError(t, err)
				require.Len(t, m, 1)
				assert.Equal(t, 42.5, m[0].Value)
			},
		},
		{
			name: "success nested value",
			responseBody: map[string]interface{}{
				"metrics": map[string]interface{}{
					"cpu": 0.75,
				},
			},
			query: "metrics.cpu",
			validateMetrics: func(t *testing.T, m sdk.TimestampedMetrics, err error) {
				require.NoError(t, err)
				require.Len(t, m, 1)
				assert.Equal(t, 0.75, m[0].Value)
			},
		},
		{
			name: "success array",
			responseBody: map[string]interface{}{
				"values": []float64{1.1, 2.2, 3.3},
			},
			query: "values",
			validateMetrics: func(t *testing.T, m sdk.TimestampedMetrics, err error) {
				require.NoError(t, err)
				require.Len(t, m, 3)
				assert.Equal(t, 1.1, m[0].Value)
				assert.Equal(t, 2.2, m[1].Value)
				assert.Equal(t, 3.3, m[2].Value)
			},
		},
		{
			name: "query not found",
			responseBody: map[string]interface{}{
				"foo": "bar",
			},
			query: "missing",
			validateMetrics: func(t *testing.T, m sdk.TimestampedMetrics, err error) {
				require.Error(t, err)
				assert.Contains(t, err.Error(), `query "missing" did not match any value`)
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if tc.validateRequest != nil {
					tc.validateRequest(t, r)
				}
				json.NewEncoder(w).Encode(tc.responseBody)
			}))
			defer srv.Close()

			if tc.pluginConfig == nil {
				tc.pluginConfig = make(map[string]string)
			}
			tc.pluginConfig[configKeyAddress] = srv.URL

			plugin := NewJSONPlugin(hclog.NewNullLogger())
			err := plugin.SetConfig(tc.pluginConfig)
			require.NoError(t, err)

			metrics, err := plugin.Query(tc.query, sdk.TimeRange{})
			if tc.validateMetrics != nil {
				tc.validateMetrics(t, metrics, err)
			}
		})
	}
}
