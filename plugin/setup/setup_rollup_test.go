// Copyright (C) INFINI Labs & INFINI LIMITED.
//
// The INFINI Console is offered under the GNU Affero General Public License v3.0
// and as commercial software.
//
// For commercial licensing, contact us at:
//   - Website: infinilabs.com
//   - Email: hello@infini.ltd
//
// Open Source licensed under AGPL V3:
// This program is free software: you can redistribute it and/or modify
// it under the terms of the GNU Affero General Public License as published by
// the Free Software Foundation, either version 3 of the License, or
// (at your option) any later version.
//
// This program is distributed in the hope that it will be useful,
// but WITHOUT ANY WARRANTY; without even the implied warranty of
// MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
// GNU Affero General Public License for more details.
//
// You should have received a copy of the GNU Affero General Public License
// along with this program. If not, see <http://www.gnu.org/licenses/>.

package task

import "testing"

func TestNormalizeRollupRetention(t *testing.T) {
	cases := map[string]string{
		"":       "7d",
		"90d":    "90d",
		" 120d ": "120d",
		"48h":    "48h",
		"0d":     "7d",
		"90":     "7d",
		"90days": "7d",
		"2w":     "7d",
		"1d\"}}": "7d",
		"-5d":    "7d",
	}
	for in, want := range cases {
		if got := normalizeRollupRetention("retention", in, "7d"); got != want {
			t.Errorf("normalizeRollupRetention(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestResolveRollupRetentions(t *testing.T) {
	cases := []struct {
		name                      string
		cfg                       rollupRetentionConfig
		wantRetention             string
		wantIndexMetricsRetention string
	}{
		{"defaults", rollupRetentionConfig{}, "30d", "30d"},
		{"shared only applies to index metrics", rollupRetentionConfig{Retention: "60d"}, "60d", "60d"},
		{"override only", rollupRetentionConfig{IndexMetricsRetention: "120d"}, "30d", "120d"},
		{"both", rollupRetentionConfig{Retention: "14d", IndexMetricsRetention: "120d"}, "14d", "120d"},
		{"invalid shared falls back to default", rollupRetentionConfig{Retention: "abc", IndexMetricsRetention: "120d"}, "30d", "120d"},
		{"invalid override falls back to shared", rollupRetentionConfig{Retention: "60d", IndexMetricsRetention: "abc"}, "60d", "60d"},
	}
	for _, c := range cases {
		retention, indexMetricsRetention := resolveRollupRetentions(c.cfg)
		if retention != c.wantRetention || indexMetricsRetention != c.wantIndexMetricsRetention {
			t.Errorf("%s: got (%q, %q), want (%q, %q)", c.name, retention, indexMetricsRetention, c.wantRetention, c.wantIndexMetricsRetention)
		}
	}
}
