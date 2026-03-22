// Copyright IBM Corp. 2025
// SPDX-License-Identifier: MPL-2.0

package main

import (
	hclog "github.com/hashicorp/go-hclog"
	"github.com/hashicorp/nomad-autoscaler/plugins"
	json "github.com/hashicorp/nomad-autoscaler/plugins/builtin/apm/json/plugin"
)

func main() {
	plugins.Serve(factory)
}

// factory returns a new instance of the JSON APM plugin.
func factory(log hclog.Logger) interface{} {
	return json.NewJSONPlugin(log)
}
