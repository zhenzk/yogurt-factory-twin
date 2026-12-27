// studio-blender-mcp is a local one-build stdio MCP server. It has no HTTP listener.
package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"yogurt-factory-twin/internal/studioai"
)

type buildResult struct {
	File      string `json:"file"`
	Bytes     int    `json:"bytes"`
	Triangles int    `json:"triangles"`
}
type builder func(context.Context, studioai.Plan) (buildResult, error)
type rpcMessage struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params"`
}
type rpcWriter struct {
	mu  sync.Mutex
	out io.Writer
}

func (w *rpcWriter) send(obj any) {
	w.mu.Lock()
	defer w.mu.Unlock()
	_ = json.NewEncoder(w.out).Encode(obj)
}
func (w *rpcWriter) reply(id json.RawMessage, result any) {
	w.send(map[string]any{"jsonrpc": "2.0", "id": id, "result": result})
}
func (w *rpcWriter) fail(id json.RawMessage, code int, msg string) {
	if len(id) == 0 {
		id = json.RawMessage("null")
	}
	w.send(map[string]any{"jsonrpc": "2.0", "id": id, "error": map[string]any{"code": code, "message": msg}})
}
func toolError(msg string) map[string]any {
	return map[string]any{"isError": true, "content": []any{map[string]any{"type": "text", "text": msg}}}
}
func validID(id json.RawMessage) bool {
	if len(id) == 0 {
		return false
	}
	var v any
	d := json.NewDecoder(bytes.NewReader(id))
	d.UseNumber()
	if d.Decode(&v) != nil {
		return false
	}
	switch v.(type) {
	case string, json.Number:
		return true
	}
	return false
}
func sameID(a, b json.RawMessage) bool {
	var x, y any
	da, db := json.NewDecoder(bytes.NewReader(a)), json.NewDecoder(bytes.NewReader(b))
	da.UseNumber()
	db.UseNumber()
	if da.Decode(&x) != nil || db.Decode(&y) != nil {
		return false
	}
	return x == y
}
func toolDescription() map[string]any {
	return map[string]any{"name": "build_model", "description": "Build a bounded metre-scale GLB using a trusted Blender primitive modeller. No code or paths accepted.",
		"inputSchema":  map[string]any{"type": "object", "additionalProperties": false, "required": []string{"plan"}, "properties": map[string]any{"plan": studioai.Schema()}},
		"outputSchema": map[string]any{"type": "object", "additionalProperties": false, "required": []string{"file", "bytes", "triangles"}, "properties": map[string]any{"file": map[string]any{"type": "string", "enum": []string{"model.glb"}}, "bytes": map[string]any{"type": "integer"}, "triangles": map[string]any{"type": "integer"}}}}
}
func callPlan(raw json.RawMessage) (studioai.Plan, error) {
	var p studioai.Plan
	var obj map[string]json.RawMessage
	if json.Unmarshal(raw, &obj) != nil || len(obj) != 2 {
		return p, errors.New("invalid tool params")
	}
	var name string
	if json.Unmarshal(obj["name"], &name) != nil || name != "build_model" {
		return p, errors.New("unknown tool")
	}
	var args map[string]json.RawMessage
	if json.Unmarshal(obj["arguments"], &args) != nil || len(args) != 1 {
		return p, errors.New("tool accepts only plan")
	}
	return studioai.DecodePlan(args["plan"])
}
func serve(in io.Reader, out io.Writer, build builder) {
	w := &rpcWriter{out: out}
	scanner := bufio.NewScanner(in)
	scanner.Buffer(make([]byte, 4096), studioai.MaxPlanBytes+16384)
	phase := 0
	protocol := ""
	used := false
	var activeID json.RawMessage
	var activeCancel context.CancelFunc
	var done chan struct{}
	for scanner.Scan() {
		raw := scanner.Bytes()
		var m rpcMessage
		if e := json.Unmarshal(raw, &m); e != nil {
			w.fail(nil, -32700, "Parse error")
			continue
		}
		hasID := validID(m.ID)
		if m.JSONRPC != "2.0" || m.Method == "" || (len(m.ID) > 0 && !hasID) {
			w.fail(nil, -32600, "Invalid Request")
			continue
		}
		if done != nil {
			select {
			case <-done:
				done = nil
				activeCancel = nil
				activeID = nil
			default:
			}
		}
		if m.Method == "notifications/cancelled" && !hasID {
			var p struct {
				RequestID json.RawMessage `json:"requestId"`
			}
			if json.Unmarshal(m.Params, &p) == nil && activeCancel != nil && validID(p.RequestID) && sameID(p.RequestID, activeID) {
				activeCancel()
			}
			continue
		}
		if m.Method == "notifications/initialized" && !hasID {
			if phase == 1 {
				phase = 2
			}
			continue
		}
		if !hasID {
			continue
		}
		switch m.Method {
		case "initialize":
			if phase != 0 {
				w.fail(m.ID, -32600, "Already initialized")
				continue
			}
			var p struct {
				ProtocolVersion string `json:"protocolVersion"`
			}
			if json.Unmarshal(m.Params, &p) != nil || p.ProtocolVersion == "" {
				w.fail(m.ID, -32602, "Invalid initialize params")
				continue
			}
			v := p.ProtocolVersion
			if v != "2024-11-05" && v != "2025-06-18" {
				v = "2025-06-18"
			}
			w.reply(m.ID, map[string]any{"protocolVersion": v, "capabilities": map[string]any{"tools": map[string]any{"listChanged": false}}, "serverInfo": map[string]string{"name": "studio-blender-mcp", "version": "0.6.0"}})
			protocol = v
			phase = 1
		case "ping":
			w.reply(m.ID, map[string]any{})
		case "tools/list":
			if phase != 2 {
				w.fail(m.ID, -32002, "Server not initialized")
				continue
			}
			desc := toolDescription()
			if protocol == "2024-11-05" {
				delete(desc, "outputSchema")
			}
			w.reply(m.ID, map[string]any{"tools": []any{desc}})
		case "tools/call":
			if phase != 2 {
				w.fail(m.ID, -32002, "Server not initialized")
				continue
			}
			if used {
				w.reply(m.ID, toolError("This worker accepts one build only."))
				continue
			}
			p, e := callPlan(m.Params)
			if e != nil {
				w.reply(m.ID, toolError(e.Error()))
				continue
			}
			used = true
			ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
			activeCancel = cancel
			id := append(json.RawMessage(nil), m.ID...)
			activeID = id
			done = make(chan struct{})
			finished := done
			go func() {
				defer close(finished)
				defer cancel()
				result, e := build(ctx, p)
				if ctx.Err() != nil {
					w.reply(id, toolError("Model build cancelled or timed out."))
					return
				}
				if e != nil {
					w.reply(id, toolError(e.Error()))
					return
				}
				raw, _ := json.Marshal(result)
				response := map[string]any{"isError": false, "content": []any{map[string]any{"type": "text", "text": string(raw)}}}
				if protocol == "2025-06-18" {
					response["structuredContent"] = result
				}
				w.reply(id, response)
			}()
		default:
			w.fail(m.ID, -32601, "Method not found")
		}
	}
	// EOF cancels any still-running subprocess and waits until it has been reaped.
	if activeCancel != nil {
		activeCancel()
	}
	if done != nil {
		<-done
	}
}

type boundedLog struct {
	mu    sync.Mutex
	bytes int
}

func (l *boundedLog) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.bytes < 16384 {
		l.bytes += min(len(p), 16384-l.bytes)
	}
	return len(p), nil
}

func locate(blender, script, job string) (string, string, string, error) {
	values := []string{blender, script, job}
	for _, s := range values {
		if !filepath.IsAbs(s) {
			return "", "", "", errors.New("absolute trusted paths required")
		}
	}
	for i, s := range values {
		r, e := filepath.EvalSymlinks(s)
		if e != nil {
			return "", "", "", errors.New("trusted path unavailable")
		}
		values[i] = r
		st, e := os.Stat(r)
		if e != nil || st.IsDir() != (i == 2) {
			return "", "", "", errors.New("invalid trusted file/directory")
		}
	}
	return values[0], values[1], values[2], nil
}
func newBuilder(blender, script, job string) builder {
	return func(ctx context.Context, p studioai.Plan) (b buildResult, err error) {
		if err = studioai.ValidatePlan(p); err != nil {
			return
		}
		planPath := filepath.Join(job, "plan.json")
		out := filepath.Join(job, "model.glb")
		tmp := filepath.Join(job, "model.tmp.glb")
		for _, x := range []string{planPath, out, tmp} {
			if _, e := os.Lstat(x); !os.IsNotExist(e) {
				return b, errors.New("job workspace is not empty")
			}
		}
		f, e := os.OpenFile(planPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if e != nil {
			return b, errors.New("cannot create job plan")
		}
		defer func() {
			_ = os.Remove(planPath)
			_ = os.Remove(tmp)
			if err != nil {
				_ = os.Remove(out)
			}
		}()
		e = json.NewEncoder(f).Encode(p)
		closeErr := f.Close()
		if e != nil || closeErr != nil {
			return b, errors.New("cannot write job plan")
		}
		cmd := exec.CommandContext(ctx, blender, "--factory-startup", "--disable-autoexec", "--background", "--threads", "2", "--python-exit-code", "1", "--python", script, "--", planPath, out)
		cmd.Dir = job
		cmd.WaitDelay = 3 * time.Second
		// Do not inherit provider/API secrets or proxy settings into the builder.
		for _, k := range []string{"SystemRoot", "WINDIR", "PATH", "LD_LIBRARY_PATH", "LANG", "LC_ALL"} {
			if v, ok := os.LookupEnv(k); ok {
				cmd.Env = append(cmd.Env, k+"="+v)
			}
		}
		cmd.Env = append(cmd.Env, "TEMP="+job, "TMP="+job, "TMPDIR="+job, "HOME="+job, "USERPROFILE="+job, "BLENDER_USER_RESOURCES="+job)
		if runtime.GOOS == "windows" && os.Getenv("SystemRoot") == "" {
			return b, errors.New("Windows runtime environment unavailable")
		}
		cmd.Stdout = &boundedLog{}
		cmd.Stderr = &boundedLog{}
		if e = cmd.Run(); e != nil {
			return b, errors.New("Blender headless build failed or timed out; inspect Blender installation/validated plan.")
		}
		b, e = checkGLB(out)
		if e != nil {
			return buildResult{}, e
		}
		return b, nil
	}
}
func checkGLB(path string) (buildResult, error) {
	fail := func() (buildResult, error) {
		return buildResult{}, errors.New("generated GLB failed geometry/format budget")
	}
	f, e := os.Open(path)
	if e != nil {
		return fail()
	}
	defer f.Close()
	raw, e := io.ReadAll(io.LimitReader(f, studioai.MaxGLBBytes+1))
	if e != nil || len(raw) < 20 || len(raw) > studioai.MaxGLBBytes {
		return fail()
	}
	if string(raw[:4]) != "glTF" || binary.LittleEndian.Uint32(raw[4:8]) != 2 || uint64(binary.LittleEndian.Uint32(raw[8:12])) != uint64(len(raw)) {
		return fail()
	}
	n := int(binary.LittleEndian.Uint32(raw[12:16]))
	if n < 2 || n > len(raw)-20 || string(raw[16:20]) != "JSON" {
		return fail()
	}
	offset := 20 + n
	if n%4 != 0 || offset+8 > len(raw) || string(raw[offset+4:offset+8]) != "BIN\x00" || uint64(binary.LittleEndian.Uint32(raw[offset:offset+4])) != uint64(len(raw)-offset-8) {
		return fail()
	}
	var doc struct {
		Asset     struct{ Version string }
		Accessors []struct {
			Count int
			Type  string
		}
		Meshes []struct {
			Primitives []struct {
				Indices    *int
				Mode       *int
				Attributes map[string]int
			}
		}
		Buffers []struct{ URI string }
		Images  []struct{ URI string }
	}
	if json.Unmarshal(raw[20:20+n], &doc) != nil || doc.Asset.Version != "2.0" || len(doc.Meshes) < 1 || len(doc.Meshes) > studioai.MaxParts {
		return fail()
	}
	for _, v := range doc.Buffers {
		if v.URI != "" {
			return fail()
		}
	}
	for _, v := range doc.Images {
		if v.URI != "" {
			return fail()
		}
	}
	triangles := 0
	for _, m := range doc.Meshes {
		for _, p := range m.Primitives {
			if p.Mode != nil && *p.Mode != 4 {
				return fail()
			}
			ix, ok := p.Attributes["POSITION"]
			if !ok {
				return fail()
			}
			if p.Indices != nil {
				ix = *p.Indices
			}
			if ix < 0 || ix >= len(doc.Accessors) {
				return fail()
			}
			c := doc.Accessors[ix].Count
			if c < 3 || c%3 != 0 || c/3 > studioai.MaxTriangles-triangles {
				return fail()
			}
			triangles += c / 3
		}
	}
	if triangles < 1 {
		return fail()
	}
	return buildResult{"model.glb", len(raw), triangles}, nil
}
func main() {
	blender := flag.String("blender", "", "Trusted Blender executable path")
	script := flag.String("script", "", "Trusted fixed Python script path")
	job := flag.String("job-dir", "", "Private job directory")
	flag.Parse()
	b, s, j, e := locate(strings.TrimSpace(*blender), strings.TrimSpace(*script), strings.TrimSpace(*job))
	if e != nil {
		fmt.Fprintln(os.Stderr, e)
		os.Exit(2)
	}
	serve(os.Stdin, os.Stdout, newBuilder(b, s, j))
}
