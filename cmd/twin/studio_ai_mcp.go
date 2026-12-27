package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sync"
	"time"

	"yogurt-factory-twin/internal/studioai"
)

type aiMCPPaths struct{ worker, blender, script string }

func aiLocalExecutable(path string) string {
	if path == "" {
		return ""
	}
	p, e := filepath.Abs(path)
	if e != nil {
		return ""
	}
	st, e := os.Stat(p)
	if e != nil || !st.Mode().IsRegular() {
		return ""
	}
	return p
}
func studioAIPaths(root string) aiMCPPaths {
	worker := os.Getenv("TWIN_BLENDER_MCP_EXECUTABLE")
	if worker == "" {
		name := "studio-blender-mcp"
		if runtime.GOOS == "windows" {
			name += ".exe"
		}
		worker = filepath.Join(root, name)
	}
	blender := os.Getenv("TWIN_BLENDER_EXECUTABLE")
	if blender == "" {
		if runtime.GOOS == "windows" {
			blender = filepath.Join(os.Getenv("ProgramFiles"), "Blender Foundation", "Blender 5.2", "blender.exe")
			if aiLocalExecutable(blender) == "" {
				blender = "C:\\Program Files\\Blender Foundation\\Blender 5.2\\blender.exe"
			}
		}
		if aiLocalExecutable(blender) == "" {
			blender, _ = exec.LookPath("blender")
		}
	}
	return aiMCPPaths{worker: aiLocalExecutable(worker), blender: aiLocalExecutable(blender), script: aiLocalExecutable(filepath.Join(root, "tools", "studio_ai_build.py"))}
}
func aiMCPEnv(dir string) []string {
	// Only OS essentials, deliberately no tokens, proxy variables, PYTHONPATH,
	// user-controlled Blender startup variables, or provider configuration.
	keys := []string{"SYSTEMROOT", "WINDIR", "PATH", "PATHEXT", "SystemDrive", "LANG", "LC_ALL"}
	out := make([]string, 0, len(keys)+8)
	for _, k := range keys {
		if v, ok := os.LookupEnv(k); ok {
			out = append(out, k+"="+v)
		}
	}
	out = append(out, "HOME="+dir, "USERPROFILE="+dir, "TMPDIR="+dir, "TEMP="+dir, "TMP="+dir, "APPDATA="+dir, "LOCALAPPDATA="+dir)
	return out
}

type aiRPC struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   json.RawMessage `json:"error,omitempty"`
	Method  string          `json:"method,omitempty"`
}

func studioRunMCP(ctx context.Context, paths aiMCPPaths, plan studioai.Plan) ([]byte, int, error) {
	if ctx.Err() != nil {
		return nil, 0, ctx.Err()
	}
	if err := studioai.ValidatePlan(plan); err != nil {
		return nil, 0, err
	}
	if paths.worker == "" || paths.blender == "" || paths.script == "" {
		return nil, 0, errors.New("missing executable")
	}
	dir, err := os.MkdirTemp("", "studio-blender-job-")
	if err != nil {
		return nil, 0, err
	}
	// Only the newly created private temporary directory is removed.
	defer os.RemoveAll(dir)
	if err = os.Chmod(dir, 0700); err != nil {
		return nil, 0, err
	}
	cmd := exec.Command(paths.worker, "--blender", paths.blender, "--script", paths.script, "--job-dir", dir)
	cmd.Dir = dir
	cmd.Env = aiMCPEnv(dir)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, 0, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		stdin.Close()
		return nil, 0, err
	}
	cmd.Stderr = io.Discard
	if err = cmd.Start(); err != nil {
		stdin.Close()
		stdout.Close()
		return nil, 0, err
	}
	lines := make(chan []byte, 8)
	readDone := make(chan struct{})
	readErr := make(chan error, 1)
	go func() {
		defer close(readDone)
		defer close(lines)
		sc := bufio.NewScanner(stdout)
		sc.Buffer(make([]byte, 4096), 1<<20)
		overflow := false
		for sc.Scan() {
			if overflow {
				continue
			}
			b := append([]byte(nil), sc.Bytes()...)
			select {
			case lines <- b:
			default:
				overflow = true
				readErr <- errors.New("mcp protocol response queue overflow")
			}
		}
		if sc.Err() != nil && !overflow {
			readErr <- sc.Err()
		}
	}()
	callActive := false
	var sendMu sync.Mutex
	// Each encoded request writes on a bounded goroutine. Closing stdin during
	// finalization also unblocks a worker that has stopped reading.
	send := func(c context.Context, msg map[string]any) error {
		b, e := json.Marshal(msg)
		if e != nil {
			return e
		}
		if len(b) > studioai.MaxPlanBytes+4096 {
			return errors.New("mcp request too large")
		}
		b = append(b, '\n')
		done := make(chan error, 1)
		go func() { sendMu.Lock(); defer sendMu.Unlock(); _, e := stdin.Write(b); done <- e }()
		select {
		case e := <-done:
			return e
		case <-c.Done():
			return c.Err()
		}
	}
	// Always ask the worker to cancel an active MCP call before closing stdio.
	// The worker itself cancels Blender's exec.CommandContext and waits for it.
	// EOF is a second cancellation path; a wedged worker is terminated.
	defer func() {
		if callActive {
			c, cancel := context.WithTimeout(context.Background(), time.Second)
			_ = send(c, map[string]any{"jsonrpc": "2.0", "method": "notifications/cancelled", "params": map[string]any{"requestId": 3, "reason": "job ended"}})
			cancel()
		}
		_ = stdin.Close()
		select {
		case <-readDone:
		case <-time.After(10 * time.Second):
			_ = cmd.Process.Kill()
			_ = stdout.Close()
			<-readDone
		}
		wait := make(chan error, 1)
		go func() { wait <- cmd.Wait() }()
		select {
		case <-wait:
		case <-time.After(3 * time.Second):
			_ = cmd.Process.Kill()
			<-wait
		}
		_ = stdout.Close()
	}()
	receive := func(c context.Context, id string) (json.RawMessage, error) {
		for n := 0; n < 32; n++ {
			select {
			case <-c.Done():
				return nil, c.Err()
			case e := <-readErr:
				return nil, e
			case b, ok := <-lines:
				if !ok {
					return nil, errors.New("mcp worker stopped")
				}
				var rpc aiRPC
				if json.Unmarshal(b, &rpc) != nil || rpc.JSONRPC != "2.0" {
					return nil, errors.New("invalid mcp response")
				}
				if len(rpc.ID) == 0 && rpc.Method != "" {
					continue
				}
				if string(rpc.ID) != id || len(rpc.Error) > 0 || len(rpc.Result) == 0 {
					return nil, errors.New("mcp request failed")
				}
				return rpc.Result, nil
			}
		}
		return nil, errors.New("mcp notification limit")
	}
	handshake, stop := context.WithTimeout(ctx, 10*time.Second)
	defer stop()
	if err = send(handshake, map[string]any{"jsonrpc": "2.0", "id": 1, "method": "initialize", "params": map[string]any{"protocolVersion": "2025-06-18", "capabilities": map[string]any{}, "clientInfo": map[string]string{"name": "digital-twin-factory", "version": StudioVersion}}}); err != nil {
		return nil, 0, err
	}
	raw, err := receive(handshake, "1")
	if err != nil {
		return nil, 0, err
	}
	var initial struct {
		ProtocolVersion string                     `json:"protocolVersion"`
		Capabilities    map[string]json.RawMessage `json:"capabilities"`
	}
	if json.Unmarshal(raw, &initial) != nil || (initial.ProtocolVersion != "2025-06-18" && initial.ProtocolVersion != "2024-11-05") || initial.Capabilities["tools"] == nil {
		return nil, 0, errors.New("unsupported mcp protocol")
	}
	if err = send(handshake, map[string]any{"jsonrpc": "2.0", "method": "notifications/initialized"}); err != nil {
		return nil, 0, err
	}
	if err = send(handshake, map[string]any{"jsonrpc": "2.0", "id": 2, "method": "tools/list", "params": map[string]any{}}); err != nil {
		return nil, 0, err
	}
	raw, err = receive(handshake, "2")
	if err != nil {
		return nil, 0, err
	}
	var list struct {
		Tools []struct {
			Name        string          `json:"name"`
			InputSchema json.RawMessage `json:"inputSchema"`
		} `json:"tools"`
	}
	if json.Unmarshal(raw, &list) != nil || len(list.Tools) > 16 {
		return nil, 0, errors.New("invalid mcp tools")
	}
	found := false
	for _, tool := range list.Tools {
		if tool.Name == "build_model" && len(tool.InputSchema) > 2 {
			found = true
		}
	}
	if !found {
		return nil, 0, errors.New("required mcp tool missing")
	}
	stop()
	callActive = true
	if err = send(ctx, map[string]any{"jsonrpc": "2.0", "id": 3, "method": "tools/call", "params": map[string]any{"name": "build_model", "arguments": map[string]any{"plan": plan}}}); err != nil {
		return nil, 0, err
	}
	raw, err = receive(ctx, "3")
	if err != nil {
		return nil, 0, err
	}
	callActive = false
	var result struct {
		IsError           bool `json:"isError"`
		StructuredContent struct {
			File      string `json:"file"`
			Bytes     int    `json:"bytes"`
			Triangles int    `json:"triangles"`
		} `json:"structuredContent"`
		Content []json.RawMessage `json:"content"`
	}
	if json.Unmarshal(raw, &result) != nil || result.IsError {
		return nil, 0, errors.New("mcp build failed")
	}
	// The 2024-11-05 tool result predates structuredContent. A negotiated
	// older worker may return the same bounded metadata in one text item.
	if initial.ProtocolVersion == "2024-11-05" && result.StructuredContent.File == "" {
		if len(result.Content) != 1 {
			return nil, 0, errors.New("invalid legacy mcp content")
		}
		var item struct {
			Type string `json:"type"`
			Text string `json:"text"`
		}
		if json.Unmarshal(result.Content[0], &item) != nil || item.Type != "text" || len(item.Text) > 4096 || json.Unmarshal([]byte(item.Text), &result.StructuredContent) != nil {
			return nil, 0, errors.New("invalid legacy mcp metadata")
		}
	}
	res := result.StructuredContent
	if res.File != "model.glb" || res.Bytes < 20 || res.Bytes > studioai.MaxGLBBytes || res.Triangles < 1 || res.Triangles > studioai.MaxTriangles {
		return nil, 0, errors.New("mcp output limits")
	}
	// Never follow the tool's output path. Only the fixed regular output file
	// in our private temporary directory is accepted; no symlinks.
	modelPath := filepath.Join(dir, "model.glb")
	st, err := os.Lstat(modelPath)
	if err != nil || !st.Mode().IsRegular() || st.Size() != int64(res.Bytes) {
		return nil, 0, errors.New("mcp output file invalid")
	}
	file, err := os.Open(modelPath)
	if err != nil {
		return nil, 0, err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, int64(studioai.MaxGLBBytes)+1))
	if err != nil || len(data) != res.Bytes || len(data) > studioai.MaxGLBBytes || !bytes.Equal(data[:4], []byte("glTF")) {
		return nil, 0, errors.New("mcp output size or header invalid")
	}
	if err = studioCheckGLB(data); err != nil {
		return nil, 0, err
	}
	return data, res.Triangles, nil
}
