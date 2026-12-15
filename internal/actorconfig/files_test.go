// Copyright 2026 The Agent Substrate Authors
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package actorconfig

import (
	"strings"
	"testing"
)

func TestFiles(t *testing.T) {
	for _, tc := range []struct {
		name  string
		files map[string]string
		valid bool
	}{
		{"empty file", map[string]string{"folder/one": ""}, true},
		{"at limit", map[string]string{"one": strings.Repeat("a", 16384)}, true},
		{"combined", map[string]string{"one": strings.Repeat("a", 16384), "two": "b"}, false},
		{"escape", map[string]string{"../file": "x"}, false},
		{"parent", map[string]string{"a": "x", "a/b": "y"}, false},
		{"reserved", map[string]string{ManifestName: "x"}, false},
		{"temporary", map[string]string{"folder/.one.tmp/foo": "x"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := ValidateFiles(tc.files); (err == nil) != tc.valid {
				t.Fatalf("ValidateFiles: %v", err)
			}
		})
	}
}
