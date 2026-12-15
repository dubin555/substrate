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

package apivalidation

import (
	"strconv"
	"strings"
	"testing"

	"github.com/google/uuid"
	"google.golang.org/protobuf/proto"

	"go.ate.dev/substrate/api/ateapi/v1"
	"go.ate.dev/substrate/internal/preview"
)

func configurationForValidation(data map[string]string) *ateapi.Configuration {
	return &ateapi.Configuration{Metadata: &ateapi.ResourceMetadata{Atespace: "team", Name: "settings"}, Data: data}
}

func TestValidateCreateConfigurationRequest(t *testing.T) {
	gates := preview.NewForTest(t, string(preview.GateActorConfiguration))
	for _, tc := range []struct {
		name       string
		key, value string
		valid      bool
	}{
		{"empty file", "empty", "", true},
		{"max bytes", strings.Repeat("x", 64), strings.Repeat("a", 16384), true},
		{"empty key", "", "x", false},
		{"long key", strings.Repeat("x", 65), "x", false},
		{"large item", "file", strings.Repeat("a", 16385), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := configurationForValidation(map[string]string{tc.key: tc.value})
			errs := ValidateCreateConfigurationRequest(t.Context(), gates, &ateapi.CreateConfigurationRequest{Configuration: c})
			if (len(errs) == 0) != tc.valid {
				t.Errorf("validation returned %d errors", len(errs))
			}
		})
	}
}

func TestValidateUpdateConfigurationRequest(t *testing.T) {
	gates := preview.NewForTest(t, string(preview.GateActorConfiguration))
	for _, tc := range []struct {
		entries int
		valid   bool
	}{{0, false}, {16, true}, {17, false}} {
		data := make(map[string]string, tc.entries)
		for i := range tc.entries {
			data[strconv.Itoa(i)] = "value"
		}
		req := &ateapi.UpdateConfigurationRequest{Configuration: configurationForValidation(data)}
		errs := ValidateUpdateConfigurationRequest(t.Context(), gates, req)
		if (len(errs) == 0) != tc.valid {
			t.Errorf("%d entries: %v", tc.entries, errs)
		}
	}
}

func TestValidateGetConfigurationRequest(t *testing.T) {
	gates := preview.NewForTest(t)
	for _, tc := range []struct {
		name  string
		ref   *ateapi.ObjectRef
		valid bool
	}{
		{"valid", &ateapi.ObjectRef{Atespace: "team", Name: "tools"}, true},
		{"no parent", &ateapi.ObjectRef{Name: "tools"}, false},
		{"no name", &ateapi.ObjectRef{Atespace: "team"}, false},
		{"missing", nil, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			errs := ValidateGetConfigurationRequest(t.Context(), gates, &ateapi.GetConfigurationRequest{Configuration: tc.ref})
			if (len(errs) == 0) != tc.valid {
				t.Errorf("validation: %v", errs)
			}
		})
	}
}

func TestValidateDeleteConfigurationRequest(t *testing.T) {
	gates := preview.NewForTest(t)
	ref := &ateapi.ObjectRef{Atespace: "team", Name: "tools"}
	for _, tc := range []struct {
		target  *ateapi.ObjectRef
		options *ateapi.DeleteOptions
		valid   bool
	}{
		{ref, nil, true},
		{ref, &ateapi.DeleteOptions{Version: 1, Uid: uuid.NewString()}, true},
		{ref, &ateapi.DeleteOptions{Version: -1}, false},
		{ref, &ateapi.DeleteOptions{Uid: "invalid"}, false},
		{&ateapi.ObjectRef{Name: "tools"}, nil, false},
		{nil, nil, false},
	} {
		req := &ateapi.DeleteConfigurationRequest{Configuration: tc.target, Options: tc.options}
		errs := ValidateDeleteConfigurationRequest(t.Context(), gates, req)
		if (len(errs) == 0) != tc.valid {
			t.Errorf("delete %v: %v", req, errs)
		}
	}
}

func TestValidateListConfigurationsRequest(t *testing.T) {
	gates := preview.NewForTest(t)
	for _, tc := range []struct {
		scope string
		valid bool
	}{{"", true}, {"team", true}, {"bad/name", false}} {
		errs := ValidateListConfigurationsRequest(t.Context(), gates, &ateapi.ListConfigurationsRequest{Atespace: tc.scope})
		if (len(errs) == 0) != tc.valid {
			t.Errorf("scope %q: %v", tc.scope, errs)
		}
	}
}

func TestValidateQueryConfigurationHistoryRequest(t *testing.T) {
	gates := preview.NewForTest(t, string(preview.GateActorConfiguration))
	for _, tc := range []struct {
		name    string
		version *int64
		valid   bool
	}{
		{"list", nil, true}, {"revision", proto.Int64(1), true}, {"zero", proto.Int64(0), false}, {"negative", proto.Int64(-1), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := &ateapi.QueryConfigurationHistoryRequest{Configuration: &ateapi.ObjectRef{Atespace: "team", Name: "tools"}, ConfigurationUid: uuid.NewString(), Version: tc.version}
			errs := ValidateQueryConfigurationHistoryRequest(t.Context(), gates, req)
			if (len(errs) == 0) != tc.valid {
				t.Errorf("validation: %v", errs)
			}
		})
	}
}
