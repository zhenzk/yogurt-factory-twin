package main

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"
	"yogurt-factory-twin/internal/studioai"
)

func testPlan() studioai.Plan {
	return studioai.Plan{Name: "test pump", Description: "fixture", Components: []studioai.Component{
		{Name: "pump body", Shape: "cylinder", Size: []float64{1.2, 1.2, 2}, Position: []float64{0, 0, 1}, Color: "#8599A0", Roughness: .4, Metalness: .7},
		{Name: "base plate", Shape: "box", Size: []float64{2, 2, .15}, Position: []float64{0, 0, .075}, Color: "#234567", Roughness: .5, Metalness: .1},
	}}
}

type harness struct {
	in   *io.PipeWriter
	out  *bufio.Scanner
	done chan struct{}
}

func newHarness(t *testing.T, b builder) *harness {
	a, i := io.Pipe()
	o, z := io.Pipe()
	h := &harness{i, bufio.NewScanner(o), make(chan struct{})}
	go func() { defer close(h.done); defer z.Close(); serve(a, z, b); _ = a.Close() }()
	t.Cleanup(func() {
		_ = i.Close()
		_ = o.Close()
		select {
		case <-h.done:
		case <-time.After(4 * time.Second):
			t.Error("worker did not exit")
		}
	})
	return h
}
func (h *harness) send(t *testing.T, v any) {
	t.Helper()
	if e := json.NewEncoder(h.in).Encode(v); e != nil {
		t.Fatal(e)
	}
}
func (h *harness) read(t *testing.T) map[string]any {
	t.Helper()
	ch := make(chan bool, 1)
	go func() { ch <- h.out.Scan() }()
	select {
	case yes := <-ch:
		if !yes {
			t.Fatal("worker EOF")
		}
	case <-time.After(125 * time.Second):
		t.Fatal("response timeout")
	}
	var v map[string]any
	if e := json.Unmarshal(h.out.Bytes(), &v); e != nil {
		t.Fatal(e)
	}
	return v
}
func initWorker(t *testing.T, h *harness) {
	h.send(t, map[string]any{"jsonrpc": "2.0", "id": 1, "method": "initialize", "params": map[string]any{"protocolVersion": "2025-06-18", "capabilities": map[string]any{}, "clientInfo": map[string]string{"name": "test", "version": "1"}}})
	v := h.read(t)["result"].(map[string]any)
	if v["protocolVersion"] != "2025-06-18" {
		t.Fatal(v)
	}
	h.send(t, map[string]any{"jsonrpc": "2.0", "method": "notifications/initialized"})
	h.send(t, map[string]any{"jsonrpc": "2.0", "id": 2, "method": "tools/list"})
	tools := h.read(t)["result"].(map[string]any)["tools"].([]any)
	if len(tools) != 1 || tools[0].(map[string]any)["name"] != "build_model" {
		t.Fatal(tools)
	}
}
func call(t *testing.T, h *harness, id any, p studioai.Plan) {
	h.send(t, map[string]any{"jsonrpc": "2.0", "id": id, "method": "tools/call", "params": map[string]any{"name": "build_model", "arguments": map[string]any{"plan": p}}})
}
func TestProtocolAndCancellation(t *testing.T) {
	started := make(chan struct{})
	exited := make(chan struct{})
	h := newHarness(t, func(ctx context.Context, p studioai.Plan) (buildResult, error) {
		close(started)
		<-ctx.Done()
		close(exited)
		return buildResult{}, ctx.Err()
	})
	initWorker(t, h)
	bad := testPlan()
	bad.Components[0].Shape = "python"
	call(t, h, 3, bad)
	if h.read(t)["result"].(map[string]any)["isError"] != true {
		t.Fatal("invalid geometry accepted")
	}
	call(t, h, "job", testPlan())
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("start")
	}
	h.send(t, map[string]any{"jsonrpc": "2.0", "method": "notifications/cancelled", "params": map[string]any{"requestId": "job", "reason": "test"}})
	if h.read(t)["result"].(map[string]any)["isError"] != true {
		t.Fatal("cancel did not fail")
	}
	select {
	case <-exited:
	case <-time.After(time.Second):
		t.Fatal("cancel did not exit")
	}
}
func TestEOFReaps(t *testing.T) {
	started := make(chan struct{})
	exited := make(chan struct{})
	h := newHarness(t, func(ctx context.Context, p studioai.Plan) (buildResult, error) {
		close(started)
		<-ctx.Done()
		close(exited)
		return buildResult{}, ctx.Err()
	})
	initWorker(t, h)
	call(t, h, 3, testPlan())
	<-started
	_ = h.in.Close()
	_ = h.read(t)
	select {
	case <-exited:
	case <-time.After(time.Second):
		t.Fatal("EOF did not cancel")
	}
}
func TestActualBlender(t *testing.T) {
	blender := os.Getenv("STUDIO_TEST_BLENDER")
	if blender == "" {
		t.Skip("set STUDIO_TEST_BLENDER for real Blender integration")
	}
	script, e := filepath.Abs("../../tools/studio_ai_build.py")
	if e != nil {
		t.Fatal(e)
	}
	job := t.TempDir()
	b, s, j, e := locate(blender, script, job)
	if e != nil {
		t.Fatal(e)
	}
	h := newHarness(t, newBuilder(b, s, j))
	initWorker(t, h)
	plan := testPlan()
	plan.Components = append(plan.Components,
		studioai.Component{Name: "valve sphere", Shape: "sphere", Size: []float64{.4, .4, .4}, Position: []float64{1.3, 0, .2}, Color: "#334455", Roughness: .45, Metalness: .6},
		studioai.Component{Name: "taper cone", Shape: "cone", Size: []float64{.5, .5, .6}, Position: []float64{0, 1.4, .3}, RotationZ: 25, Color: "#778899", Roughness: .6, Metalness: .1})
	call(t, h, 3, plan)
	response := h.read(t)
	v := response["result"].(map[string]any)
	if v["isError"] != false {
		t.Fatalf("real MCP build failed: %v", v)
	}
	r := v["structuredContent"].(map[string]any)
	if r["file"] != "model.glb" || r["bytes"].(float64) < 1000 || r["triangles"].(float64) < 1 {
		t.Fatal(r)
	}
	g, e := checkGLB(filepath.Join(job, "model.glb"))
	if e != nil {
		t.Fatal(e)
	}
	if int(r["bytes"].(float64)) != g.Bytes || int(r["triangles"].(float64)) != g.Triangles {
		t.Fatal(r, g)
	}
	if _, e = os.Stat(filepath.Join(job, "plan.json")); !os.IsNotExist(e) {
		t.Fatal("plan remained")
	}
	t.Logf("actual MCP Blender generated %d bytes, %d triangles", g.Bytes, g.Triangles)
}

func TestLegacyProtocol(t *testing.T) {
	h := newHarness(t, func(_ context.Context, _ studioai.Plan) (buildResult, error) {
		return buildResult{"model.glb", 5000, 12}, nil
	})
	h.send(t, map[string]any{"jsonrpc": "2.0", "id": 1, "method": "initialize", "params": map[string]any{"protocolVersion": "2024-11-05", "capabilities": map[string]any{}, "clientInfo": map[string]string{"name": "test", "version": "1"}}})
	if h.read(t)["result"].(map[string]any)["protocolVersion"] != "2024-11-05" {
		t.Fatal("unsupported legacy")
	}
	h.send(t, map[string]any{"jsonrpc": "2.0", "method": "notifications/initialized"})
	h.send(t, map[string]any{"jsonrpc": "2.0", "id": 2, "method": "tools/list"})
	desc := h.read(t)["result"].(map[string]any)["tools"].([]any)[0].(map[string]any)
	if _, ok := desc["outputSchema"]; ok {
		t.Fatal("2025 schema returned to 2024 client")
	}
	call(t, h, 3, testPlan())
	result := h.read(t)["result"].(map[string]any)
	if result["isError"] != false {
		t.Fatal(result)
	}
	if _, ok := result["structuredContent"]; ok {
		t.Fatal("2025 structured content returned to 2024 client")
	}
	text := result["content"].([]any)[0].(map[string]any)["text"].(string)
	var r buildResult
	if json.Unmarshal([]byte(text), &r) != nil || r.File != "model.glb" {
		t.Fatal(text)
	}
}
