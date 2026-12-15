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

package configuration

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	"go.ate.dev/substrate/api/ateapi/v1"
	"go.ate.dev/substrate/internal/e2e"
	"go.ate.dev/substrate/internal/preview"
	"go.ate.dev/substrate/internal/resources"
)

// Each probe reads its own task and the requested rubric version before accepting HTTP.
func TestInitialConfiguration(t *testing.T) {
	e2e.RequirePreview(t, preview.GateActorConfiguration)
	ctx := t.Context()
	clients := e2e.GetClients()
	api := clients.SubstrateAPI
	space, base := e2e.DeployProbe(t, "config-startup", e2e.WithoutGoldenSnapshot())
	rc, err := e2e.NewRouterClient(t, ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(rc.Close)
	tmpl := proto.CloneOf(base)
	tmpl.Metadata = &ateapi.ResourceMetadata{Atespace: space, Name: "configured"}
	tmpl.Status = nil
	cfg := &ateapi.ActorConfigDataSource{Items: []*ateapi.ActorConfigItem{{Key: "task", Path: "task"}, {Key: "rules", Path: "rules"}}}
	tmpl.Volumes = append(tmpl.Volumes, &ateapi.Volume{Name: "input", SystemInfo: &ateapi.SystemInfoVolumeSource{DataSources: []*ateapi.SystemInfoDataSource{{ActorConfig: cfg}}}})
	c := tmpl.Containers[0]
	c.VolumeMounts = append(c.VolumeMounts, &ateapi.VolumeMount{Name: "input", MountPath: "/input"})
	c.Env = append(c.Env, &ateapi.EnvVar{Name: "PROBE_CONFIG_DIR", Value: "/input"})
	created, err := api.CreateActorTemplate(ctx, &ateapi.CreateActorTemplateRequest{ActorTemplate: tmpl})
	if err != nil {
		t.Fatal(err)
	}
	cleanup := func(fn func(context.Context) error) {
		t.Cleanup(func() {
			ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
			defer cancel()
			if err := fn(ctx); err != nil {
				t.Error(err)
			}
		})
	}
	cleanup(func(ctx context.Context) error {
		_, err := api.DeleteActorTemplate(ctx, &ateapi.DeleteActorTemplateRequest{ActorTemplate: e2e.TemplateRef(created)})
		return err
	})
	source := &ateapi.ObjectRef{Atespace: space, Name: "rubric"}
	first, err := api.CreateConfiguration(ctx, &ateapi.CreateConfigurationRequest{Configuration: &ateapi.Configuration{Metadata: &ateapi.ResourceMetadata{Atespace: space, Name: source.Name}, Data: map[string]string{"criteria": "original"}}})
	if err != nil {
		t.Fatal(err)
	}
	cleanup(func(ctx context.Context) error {
		_, err := api.DeleteConfiguration(ctx, &ateapi.DeleteConfigurationRequest{Configuration: source})
		return err
	})
	rubric := &ateapi.ConfigurationReference{Configuration: source, ConfigurationUid: first.Metadata.Uid, Version: first.Metadata.Version, Key: "criteria"}
	for _, name := range []string{"alpha", "beta"} {
		ref := &ateapi.ObjectRef{Atespace: space, Name: name}
		binding := &ateapi.ConfigurationBinding{Items: []*ateapi.ConfigurationInput{{Key: "task", Inline: proto.String(name)}, {Key: "rules", Reference: rubric}}}
		req := &ateapi.CreateActorRequest{Actor: &ateapi.Actor{Metadata: &ateapi.ResourceMetadata{Atespace: space, Name: name}, ActorTemplate: e2e.TemplateRef(created)}}
		if name == "alpha" {
			req.InitialConfiguration = binding
		}
		a, err := api.CreateActor(ctx, req)
		if err != nil {
			t.Fatal(err)
		}
		cleanup(func(ctx context.Context) error {
			_, err := e2e.RetryAborted(t, ctx, api.DeleteActor, &ateapi.DeleteActorRequest{Actor: ref})
			return err
		})
		if name == "beta" {
			if _, err := api.ResumeActor(ctx, &ateapi.ResumeActorRequest{Actor: ref}); status.Code(err) != codes.FailedPrecondition {
				t.Fatalf("without binding: %v", err)
			}
			if _, err := e2e.RetryAborted(t, ctx, api.ConfigureActor, &ateapi.ConfigureActorRequest{Actor: ref, Binding: binding, Options: &ateapi.ConfigureActorRequest_Options{ActorUid: a.Metadata.Uid}}); err != nil {
				t.Fatal(err)
			}
		}
		got, err := api.InspectActorConfiguration(ctx, &ateapi.InspectActorConfigurationRequest{Actor: ref})
		if err != nil || got.GetBinding().GetActorUid() != a.Metadata.Uid {
			t.Fatalf("inspect binding: %v", err)
		}
		if _, err := e2e.ResumeActorAwaitCapacity(t, ctx, clients, &ateapi.ResumeActorRequest{Actor: ref}); err != nil {
			t.Fatal(err)
		}
		actor := resources.ActorRefFromObjectRef(ref)
		boot := checkFiles(t, rc, actor)
		if name != "alpha" {
			continue
		}

		next := proto.CloneOf(first)
		next.Data["criteria"] = "new"
		if _, err := api.UpdateConfiguration(ctx, &ateapi.UpdateConfigurationRequest{Configuration: next}); err != nil {
			t.Fatal(err)
		}
		suspended, err := e2e.RetryAborted(t, ctx, api.SuspendActor, &ateapi.SuspendActorRequest{
			Actor: ref, Options: &ateapi.SuspendOptions{Mode: ateapi.DurabilityMode_DURABILITY_MODE_SYNCHRONOUS},
		})
		if err != nil {
			t.Fatal(err)
		}
		state := suspended.GetActor().GetStatus()
		if state.GetState() != ateapi.ActorState_ACTOR_STATE_SUSPENDED || len(state.GetSnapshots()) != 1 ||
			state.Snapshots[0].GetFidelity() != ateapi.SnapshotFidelity_SNAPSHOT_FIDELITY_MEMORY {
			t.Fatal("expected a suspended actor with a memory snapshot")
		}

		md := got.Binding.Metadata
		guards := &ateapi.ConfigureActorRequest_Options{ActorUid: a.Metadata.Uid, BindingUid: md.Uid, BindingVersion: md.Version}
		replacement := proto.CloneOf(binding)
		replacement.Items[0].Inline = proto.String("changed")
		for op, change := range map[string]*ateapi.ConfigureActorRequest{
			"replace": {Actor: ref, Options: guards, Binding: replacement},
			"clear":   {Actor: ref, Options: guards, Clear: proto.Bool(true)},
		} {
			if _, err := e2e.RetryAborted(t, ctx, api.ConfigureActor, change); status.Code(err) != codes.FailedPrecondition {
				t.Fatalf("%s with a memory snapshot: got %v, want FAILED_PRECONDITION", op, err)
			}
		}
		if _, err := e2e.ResumeActorAwaitCapacity(t, ctx, clients, &ateapi.ResumeActorRequest{Actor: ref}); err != nil {
			t.Fatal(err)
		}
		if checkFiles(t, rc, actor) != boot {
			t.Fatal("probe restarted instead of resuming from memory")
		}
	}
}

// A restored process can remember the original inputs even if the mount is empty.
func checkFiles(t *testing.T, rc *e2e.RouterClient, actor resources.ActorRef) string {
	t.Helper()
	get := func(path string) map[string]string {
		t.Helper()
		resp, err := rc.Get(t.Context(), actor, path)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("%s: %s", path, resp.Status)
		}
		var result map[string]string
		if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
			t.Fatal(err)
		}
		return result
	}
	startup := get("/startup")
	if startup["boot"] == "" {
		t.Fatal("missing process marker")
	}
	for key, want := range map[string]string{"task": actor.Name, "rules": "original"} {
		if startup[key] != want {
			t.Fatalf("%s: wrong %s at startup", actor.Name, key)
		}
		file := get("/readfile?path=/input/" + key)
		if file["error"] != "" || file["content"] != want {
			t.Fatalf("%s: wrong contents on reopening %s (read error: %s)", actor.Name, key, file["error"])
		}
	}
	return startup["boot"]
}
