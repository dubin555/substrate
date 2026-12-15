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

package functionaltest

import (
	"strings"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	"go.ate.dev/substrate/api/ateapi/v1"
	"go.ate.dev/substrate/cmd/ateapi/internal/functionaltest/harness"
	"go.ate.dev/substrate/internal/preview"
)

// Configuration history requires preview access and read permission. Reusing
// a deleted name leaves the original revisions addressable by UID.
func TestConfigurationHistoryAndAccess(t *testing.T) {
	t.Parallel()
	h := harness.New(t, harness.WithPreviewServer(preview.GateActorConfiguration), harness.WithPreviewClient())
	ctx := t.Context()
	space := h.CreateAtespace(strings.Repeat("p", 63))
	ref := &ateapi.ObjectRef{Atespace: space, Name: strings.Repeat("a", 63)}
	obj := &ateapi.Configuration{Metadata: &ateapi.ResourceMetadata{Atespace: space, Name: ref.Name}, Data: map[string]string{"tool": "inspect"}}
	create := &ateapi.CreateConfigurationRequest{Configuration: obj}
	if _, err := h.ControlWithoutPreview().CreateConfiguration(ctx, create); status.Code(err) != codes.FailedPrecondition {
		t.Fatalf("without opt-in: %v", err)
	}
	first, err := h.Control.CreateConfiguration(ctx, create)
	if err != nil {
		t.Fatal(err)
	}
	read := &ateapi.QueryConfigurationHistoryRequest{Configuration: ref, ConfigurationUid: first.Metadata.Uid, Version: proto.Int64(first.Metadata.Version)}
	if _, err := h.ClientAs("outsider").QueryConfigurationHistory(ctx, read); status.Code(err) != codes.PermissionDenied {
		t.Fatalf("unauthorized history: %v", err)
	}
	change := proto.CloneOf(first)
	change.Data["tool"] = strings.Repeat("a", 16384)
	change.Data["extra"] = "x"
	if _, err := h.Control.UpdateConfiguration(ctx, &ateapi.UpdateConfigurationRequest{Configuration: change}); status.Code(err) != codes.InvalidArgument {
		t.Fatalf("oversized input: %v", err)
	}
	delete(change.Data, "extra")
	if _, err := h.Control.UpdateConfiguration(ctx, &ateapi.UpdateConfigurationRequest{Configuration: change}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Control.UpdateConfiguration(ctx, &ateapi.UpdateConfigurationRequest{Configuration: first}); status.Code(err) != codes.Aborted {
		t.Fatalf("stale update: %v", err)
	}
	other := proto.CloneOf(create)
	other.Configuration.Metadata.Name = strings.Repeat("b", 63)
	if _, err = h.Control.CreateConfiguration(ctx, other); err != nil {
		t.Fatal(err)
	}
	for _, scope := range []string{space, ""} {
		opts := &ateapi.ListOptions{PageSize: 1}
		for _, want := range []string{ref.Name, other.Configuration.Metadata.Name} {
			list, err := h.ControlWithoutPreview().ListConfigurations(ctx, &ateapi.ListConfigurationsRequest{Atespace: scope, Options: opts})
			if err != nil || len(list.GetConfigurations()) != 1 || list.Configurations[0].Metadata.Name != want {
				t.Fatalf("list with maximum length names: %v", err)
			}
			opts.PageToken = list.NextPageToken
		}
	}
	history := proto.CloneOf(read)
	history.Version = nil
	history.Options = &ateapi.ListOptions{PageSize: 1}
	for i := range 2 {
		page, err := h.Control.QueryConfigurationHistory(ctx, history)
		if err != nil || len(page.GetVersions()) != 1 || (i == 0) != (page.NextPageToken != "") {
			t.Fatalf("history page %d: %v", i, err)
		}
		history.Options.PageToken = page.NextPageToken
	}
	deleted, err := h.ControlWithoutPreview().DeleteConfiguration(ctx, &ateapi.DeleteConfigurationRequest{Configuration: ref})
	if err != nil || deleted.GetMetadata().GetDeleteTime() == nil {
		t.Fatalf("cleanup: %v", err)
	}
	replacement, err := h.Control.CreateConfiguration(ctx, create)
	if err != nil || replacement.Metadata.Uid == first.Metadata.Uid {
		t.Fatalf("name reuse: %v", err)
	}
	original, err := h.Control.QueryConfigurationHistory(ctx, read)
	if err != nil || !proto.Equal(original.GetConfiguration(), first) {
		t.Fatalf("historical read after replacement: %v", err)
	}
}
