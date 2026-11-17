// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

package config

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/1yes-pro/engine/internal/py"
)

// Эталоны – conform/py/gen_config.py → testdata/config/env.json: импорт engine.config в окружении случая.

func TestAsPython(t *testing.T) {
	b, err := os.ReadFile("../../testdata/config/env.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Env  map[string]string `json:"env"`
		Want map[string]any    `json:"want"`
		Err  []string          `json:"err"`
	}
	if err := json.Unmarshal(b, &cases); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = Load(os.LookupEnv) }()
	for _, c := range cases {
		err := Load(func(k string) (string, bool) { v, ok := c.Env[k]; return v, ok })
		if c.Err != nil {
			if err == nil || py.TypeOf(err) != c.Err[0] || err.(*py.Exc).Msg != c.Err[1] {
				t.Errorf("%v: Go %v, Python %v", c.Env, err, c.Err)
			}
			continue
		}
		if err != nil {
			t.Errorf("%v: Go %v", c.Env, err)
			continue
		}
		opt := func(s string) any {
			if s == "" {
				return nil
			}
			return s
		}
		num := func(p *int) any {
			if p == nil {
				return nil
			}
			return float64(*p)
		}
		got := map[string]any{"HOME": Home, "SRC_CACHE": SrcCache, "LAB": Lab, "SHOTS": Shots, "FONT_DIR": FontDir,
			"TEMPLATIZE_URL": TemplatizeURL, "DISTRIBUTOR_URL": DistributorURL, "GATEWAY_URL": GatewayURL,
			"WORKERS": num(Workers), "PROCS": num(Procs), "OPENROUTER_KEY": opt(OpenRouterKey),
			"OPENROUTER_URL": OpenRouterURL, "OPENROUTER_PROXY": opt(OpenRouterProxy), "FLOW_MODEL": FlowModel,
			"FLOW_EFFORT": FlowEffort, "CELL_MODEL": CellModel, "CELL_EFFORT": CellEffort,
			"SUGGEST_EFFORT": SuggestEffort}
		for k, w := range c.Want {
			if got[k] != w {
				t.Errorf("%v: %s – Go %#v, Python %#v", c.Env, k, got[k], w)
			}
		}
	}
}
