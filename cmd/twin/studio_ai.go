package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"yogurt-factory-twin/internal/studioai"
)

const (
	aiPlanTTL  = 30 * time.Minute
	aiJobTTL   = 20 * time.Minute
	aiMaxPlans = 8
	aiMaxJobs  = 4
)

type aiStoredPlan struct {
	Plan    studioai.Plan
	Expires time.Time
}
type aiJob struct {
	ID        string
	PlanID    string
	Bounds    [3]float64
	State     string
	Message   string
	Expires   time.Time
	Data      []byte
	Triangles int
	Asset     *StudioAsset
	cancel    context.CancelFunc
	importing bool
}

// localAIConfigRecord is used solely as input/output of the encrypted local
// settings store. Do not remove the json:"-" guard on aiConfig or use this
// record for an HTTP response, project bundle or database snapshot.
type localAIConfigRecord struct {
	BaseURL string
	APIKey  string
	Model   string
}

type studioAI struct {
	db               *sql.DB
	envConfigured    bool
	sessionScoped    bool
	localConfig      *studioLocalConfigStore
	persistenceError string
	restoreFailed    bool
	mu               sync.Mutex
	root             string
	cfg              aiConfig
	generation       uint64
	tested           bool
	providerBusy     bool
	providerTimes    []time.Time
	planTimes        []time.Time
	plans            map[string]aiStoredPlan
	scenePlans       map[string]*sceneAIPlan
	jobs             map[string]*aiJob
	active           string
	closed           bool
	ctx              context.Context
	cancel           context.CancelFunc
	wg               sync.WaitGroup
}

func newStudioAI(root string) *studioAI {
	ctx, cancel := context.WithCancel(context.Background())
	return &studioAI{root: root, plans: make(map[string]aiStoredPlan), jobs: make(map[string]*aiJob), ctx: ctx, cancel: cancel}
}

// restoreLocalConfig is a startup-only operation for a private production
// instance. Recheck the current address policy without DNS or provider calls;
// a previously tested configuration is intentionally untested after restart.
func (a *studioAI) restoreLocalConfig(store *studioLocalConfigStore) {
	if store == nil || a.sessionScoped || isRender() {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.localConfig = store
	a.tested = false
	var record localAIConfigRecord
	found, err := store.Load("ai", &record)
	if err == nil && found {
		var cfg aiConfig
		cfg, err = normalizeAIConfig(record.BaseURL, record.APIKey, record.Model)
		if err == nil {
			a.cfg = cfg
		}
	}
	if err != nil {
		a.cfg = aiConfig{}
		a.restoreFailed = true
		a.persistenceError = "本机 AI 设置无法安全恢复；请检查本地密钥、账户和地址策略，或明确清除旧凭据后重新配置。"
	}
}

// persistConfigLocked only runs under the AI lock and the current authorized
// account action grant. Commit successful storage before changing live state;
// never report an in-memory-only save as a durable one.
func (a *studioAI) persistConfigLocked(cfg aiConfig, clearKey bool) error {
	if a.db != nil {
		if err := aiSettingsSaveDB(a.db, cfg); err != nil {
			a.persistenceError = "无法把 AI 设置保存到数据库。"
			return errors.New("AI 设置未保存到数据库")
		}
		a.persistenceError = ""
	}
	if a.localConfig == nil {
		return nil
	}
	if a.restoreFailed && !clearKey {
		return errors.New("本机 AI 设置尚未恢复；请先修复密钥并重启，或明确清除旧凭据，不会覆盖现有记录")
	}
	if a.restoreFailed || (clearKey && a.persistenceError != "") {
		if err := a.localConfig.Delete("ai"); err != nil {
			a.persistenceError = "无法清除旧的本机 AI 设置；请检查本地密钥目录及账户权限。"
			return errors.New("无法清除旧的本机 AI 设置")
		}
		// An explicit clear allows recovering an unreadable old AI record,
		// but never silently clears other integrations sharing the key.
		a.restoreFailed = false
		// If writing replacement settings fails, the explicit removal must
		// still revoke the previous in-memory key and test generation.
		a.cfg = aiConfig{}
		a.tested = false
		a.generation++
	}
	if err := a.localConfig.Save("ai", localAIConfigRecord{BaseURL: cfg.BaseURL, APIKey: cfg.APIKey, Model: cfg.Model}); err != nil {
		a.persistenceError = "无法安全保存本机 AI 设置；请检查本地密钥目录及账户权限。"
		return errors.New("本机 AI 设置未保存")
	}
	a.persistenceError = ""
	return nil
}

func (a *studioAI) close() {
	if a == nil {
		return
	}
	a.mu.Lock()
	if !a.closed {
		a.closed = true
		a.cancel()
		a.cfg = aiConfig{}
		a.tested = false
		a.plans = make(map[string]aiStoredPlan)
		a.scenePlans = nil
		for _, j := range a.jobs {
			if j.cancel != nil {
				j.cancel()
			}
			j.Data = nil
		}
	}
	a.mu.Unlock()
	// Job workers have a bounded cancellation/exit path.  Shutdown never waits for user input.
	a.wg.Wait()
}

func (a *studioAI) prune(now time.Time) {
	for id, p := range a.plans {
		if now.After(p.Expires) {
			delete(a.plans, id)
		}
	}
	for id, j := range a.jobs {
		if id != a.active && !j.importing && now.After(j.Expires) {
			delete(a.jobs, id)
		}
	}
	clip := func(x []time.Time, d time.Duration) []time.Time {
		i := 0
		for i < len(x) && now.Sub(x[i]) >= d {
			i++
		}
		return append([]time.Time(nil), x[i:]...)
	}
	a.providerTimes = clip(a.providerTimes, time.Minute)
	a.planTimes = clip(a.planTimes, 30*time.Minute)
}

func aiReadJSON(w http.ResponseWriter, r *http.Request, dst any) error {
	if r.Body == nil {
		return errors.New("empty body")
	}
	r.Body = http.MaxBytesReader(w, r.Body, 24<<10)
	d := json.NewDecoder(r.Body)
	d.DisallowUnknownFields()
	if e := d.Decode(dst); e != nil {
		return e
	}
	var trailing any
	if e := d.Decode(&trailing); e != io.EOF {
		return errors.New("trailing body")
	}
	return nil
}
func aiCredentialTransport(r *http.Request) bool {
	if r.TLS != nil {
		return true
	}
	host, _, e := net.SplitHostPort(r.RemoteAddr)
	return e == nil && net.ParseIP(host) != nil && net.ParseIP(host).IsLoopback()
}
func (a *studioAI) configViewLocked() map[string]any {
	paths := studioAIPaths(a.root)
	if a.sessionScoped {
		paths.worker = ""
		paths.blender = ""
		paths.script = ""
	}
	storage, persistence := "memory", "session"
	if a.db != nil {
		storage, persistence = "sqlite-encrypted", "database"
	}
	if a.localConfig != nil {
		storage, persistence = "local-encrypted", "local-encrypted"
	}
	if a.envConfigured {
		storage, persistence = "environment", "environment"
	}
	return map[string]any{"persistence": persistence, "persistenceError": a.persistenceError, "sessionScoped": a.sessionScoped, "layoutOnly": a.sessionScoped, "enabled": true, "adminOnly": true, "baseURL": a.cfg.BaseURL, "model": a.cfg.Model, "keyConfigured": a.cfg.APIKey != "", "providerTested": a.tested, "workerAvailable": paths.worker != "", "blenderAvailable": paths.blender != "", "scriptAvailable": paths.script != "", "protocol": "2025-06-18", "transport": "stdio", "credentialStorage": storage, "planTTLMinutes": int(aiPlanTTL / time.Minute), "jobTTLMinutes": int(aiJobTTL / time.Minute), "maxJobs": aiMaxJobs, "maxGLBBytes": studioai.MaxGLBBytes, "maxComponents": studioai.MaxParts}
}
func (a *studioAI) configRoute(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		a.mu.Lock()
		out := a.configViewLocked()
		a.mu.Unlock()
		writeJSON(w, 200, out)
	case http.MethodPost:
		var in struct {
			BaseURL  string `json:"baseURL"`
			APIKey   string `json:"apiKey"`
			Model    string `json:"model"`
			ClearKey bool   `json:"clearKey"`
		}
		if aiReadJSON(w, r, &in) != nil {
			errJSON(w, 400, "AI 设置格式无效")
			return
		}
		in.APIKey = strings.TrimSpace(in.APIKey)
		if in.APIKey != "" && !aiCredentialTransport(r) {
			errJSON(w, 403, "远程提交 API Key 必须使用 HTTPS；本机可使用回环地址")
			return
		}
		if in.ClearKey && in.APIKey != "" {
			errJSON(w, 400, "不能同时清除和设置 API Key")
			return
		}
		cfg, e := normalizeAIConfig(in.BaseURL, in.APIKey, in.Model)
		if e != nil {
			switch e.Error() {
			case "Base URL 无效：请输入 HTTP(S) 服务地址，不含用户信息、查询、片段或编码路径",
				"本地 AI 测试未获允许（TWIN_AI_ALLOW_LOOPBACK=1）",
				"默认只允许 HTTPS 公网域名；内网/HTTP 需部署方显式白名单",
				"默认只允许 HTTPS 公网域名", "内部域名需要精确的部署白名单",
				"AI 地址属于禁止访问的网络范围", "API Key 格式或长度无效", "模型 ID 格式或长度无效", "Base URL / 模型 ID 不得包含 API Key":
				errJSON(w, 400, e.Error())
			default:
				errJSON(w, 400, "Base URL、API Key 或模型格式无效，或未通过地址安全策略")
			}
			return
		}
		a.mu.Lock()
		defer a.mu.Unlock()
		if a.closed {
			errJSON(w, 503, "AI 模块正在停止")
			return
		}
		if in.APIKey == "" && !in.ClearKey && a.cfg.APIKey != "" {
			if cfg.BaseURL != a.cfg.BaseURL {
				errJSON(w, 400, "修改 Base URL 需重新输入 API Key 或明确清除旧凭据")
				return
			}
			cfg.APIKey = a.cfg.APIKey
		}
		if cfg.APIKey != "" && (strings.Contains(cfg.BaseURL, cfg.APIKey) || strings.Contains(cfg.Model, cfg.APIKey)) {
			errJSON(w, 400, "凭据不能出现在 Base URL 或模型字段")
			return
		}
		grant, valid := studioAccountAction(r)
		if !valid {
			errJSON(w, 403, errStudioAccountRevoked.Error())
			return
		}
		if err := a.persistConfigLocked(cfg, in.ClearKey); err != nil {
			grant()
			errJSON(w, 409, err.Error())
			return
		}
		if cfg != a.cfg {
			a.cfg = cfg
			a.tested = false
			a.generation++
		}
		grant()
		writeJSON(w, 200, a.configViewLocked())
	default:
		errJSON(w, 405, "不支持的 AI 设置方法")
	}
}
func (a *studioAI) providerFailure(w http.ResponseWriter, cfg aiConfig, e error) {
	// Never return provider body, URL query, or exception to the browser.
	// The adapter returns fixed safe Chinese category errors, but this boundary
	// intentionally uses its own categories to remain safe if that changes.
	if errors.Is(e, context.DeadlineExceeded) || e.Error() == "AI 请求超时" || e.Error() == "AI 请求已取消或超时" {
		errJSON(w, 504, "AI 服务请求超时，请检查地址或模型后重试")
		return
	}
	if errors.Is(e, context.Canceled) {
		errJSON(w, 408, "AI 服务请求已取消")
		return
	}
	switch e.Error() {
	case "模型方案未通过 JSON/几何安全校验，请简化需求或更换模型", "模型方案超出 JSON 长度限制", "模型返回包含敏感内容，已拒绝":
		errJSON(w, 422, "模型方案未通过安全校验，请简化需求或更换兼容模型")
	case "模型目录不是兼容的 /models JSON 格式":
		errJSON(w, 502, "该服务未返回兼容的模型目录，可手工填写模型后测试")
	case "模型返回的不是兼容的 chat/completions JSON", "模型没有返回完整文本（可能不兼容、已拦截或被截断）":
		errJSON(w, 502, "该模型未返回兼容、完整的 chat/completions 文本")
	case "AI 服务重定向已阻止，请填写最终 Base URL":
		errJSON(w, 502, "服务重定向已阻止，请填写最终 Base URL")
	case "AI 服务连接失败：请检查地址、网络及部署白名单", "AI 域名解析失败", "AI 域名解析无有效地址", "AI 域名解析到禁止访问的网络范围", "AI 网络地址不匹配", "AI 服务连接失败":
		errJSON(w, 502, "AI 服务网络连接失败，请检查域名解析、网络及部署白名单")
	case "AI 响应读取失败或超过 1 MiB 限制":
		errJSON(w, 502, "AI 服务响应读取失败或过大")
	default:
		var code int
		if _, scanErr := fmt.Sscanf(e.Error(), "AI 服务返回 HTTP %d；请检查地址、密钥及模型权限", &code); scanErr == nil && code >= 400 && code <= 599 && e.Error() == fmt.Sprintf("AI 服务返回 HTTP %d；请检查地址、密钥及模型权限", code) {
			switch code {
			case 401, 403:
				errJSON(w, 502, fmt.Sprintf("AI 服务 HTTP %d：请检查 API Key 与模型访问权限", code))
			case 404:
				errJSON(w, 502, "AI 服务 HTTP 404：请检查 Base URL 前缀和模型 ID")
			case 429:
				errJSON(w, 429, "AI 服务 HTTP 429：供应商限流或额度不足")
			default:
				errJSON(w, 502, fmt.Sprintf("AI 服务 HTTP %d：请检查模型服务状态", code))
			}
			return
		}
		errJSON(w, 502, "AI 服务调用失败，请检查 Base URL、API Key、模型及服务兼容性")
	}
}
func studioFinishSmallBody(w http.ResponseWriter, r *http.Request) bool {
	if r.Body != nil && r.Body != http.NoBody {
		if _, e := io.Copy(io.Discard, http.MaxBytesReader(w, r.Body, 4096)); e != nil {
			errJSON(w, 400, "请求体无效或过大")
			return false
		}
	}
	return studioAccountRecheck(w, r)
}
func (a *studioAI) providerRoute(w http.ResponseWriter, r *http.Request, kind string) {
	if r.Method != http.MethodPost {
		errJSON(w, 405, "必须明确提交请求后才能调用 AI 服务")
		return
	}
	if kind != "plan" && !studioFinishSmallBody(w, r) {
		return
	}
	var prompt, previousID string
	if kind == "plan" {
		var in struct {
			Prompt         string `json:"prompt"`
			PreviousPlanID string `json:"previousPlanID"`
		}
		if aiReadJSON(w, r, &in) != nil {
			errJSON(w, 400, "建模请求格式无效")
			return
		}
		prompt, previousID = strings.TrimSpace(in.Prompt), in.PreviousPlanID
		if prompt == "" || len(prompt) > 2048 || !utf8.ValidString(prompt) {
			errJSON(w, 400, "建模需求不能为空，且最多 2048 UTF-8 字节")
			return
		}
	}
	a.mu.Lock()
	now := time.Now()
	a.prune(now)
	if a.closed {
		a.mu.Unlock()
		errJSON(w, 503, "AI 模块正在停止")
		return
	}
	if a.providerBusy {
		a.mu.Unlock()
		errJSON(w, 429, "已有 AI 服务调用正在执行，请稍候")
		return
	}
	if a.cfg.BaseURL == "" || (kind != "models" && a.cfg.Model == "") {
		a.mu.Unlock()
		errJSON(w, 409, "请先保存 Base URL 及需要的模型")
		return
	}
	if len(a.providerTimes) >= 20 || (kind == "plan" && len(a.planTimes) >= 8) {
		a.mu.Unlock()
		errJSON(w, 429, "AI 调用频率已达限制，请稍后重试")
		return
	}
	if kind == "plan" {
		if !a.tested {
			a.mu.Unlock()
			errJSON(w, 409, "请先测试当前模型配置")
			return
		}
		if a.cfg.APIKey != "" && strings.Contains(prompt, a.cfg.APIKey) {
			a.mu.Unlock()
			errJSON(w, 400, "建模需求不能包含 API Key")
			return
		}
		if previousID != "" {
			p, ok := a.plans[previousID]
			if !ok {
				a.mu.Unlock()
				errJSON(w, 404, "原方案不存在或已过期")
				return
			}
			b, _ := json.Marshal(p.Plan)
			prompt = "请基于以下已验证的上一版建模 JSON 生成一个全新的同结构方案，保留未要求修改的部分：\n" + string(b) + "\n修改需求：\n" + prompt
			if len(prompt) > 16<<10 {
				a.mu.Unlock()
				errJSON(w, 400, "上一版方案过长，请简化后重新规划")
				return
			}
		}
	}
	grant, valid := studioAccountAction(r)
	if !valid {
		a.mu.Unlock()
		errJSON(w, 403, errStudioAccountRevoked.Error())
		return
	}
	if kind == "plan" {
		a.planTimes = append(a.planTimes, now)
	}
	cfg, gen := a.cfg, a.generation
	a.providerBusy = true
	a.providerTimes = append(a.providerTimes, now)
	a.wg.Add(1)
	grant()
	a.mu.Unlock()
	defer func() { a.mu.Lock(); a.providerBusy = false; a.mu.Unlock(); a.wg.Done() }()
	ctx, cancel := context.WithTimeout(r.Context(), 65*time.Second)
	defer cancel()
	stop := context.AfterFunc(a.ctx, cancel)
	defer stop()
	if !studioAccountRecheck(w, r) {
		return
	}
	switch kind {
	case "models":
		models, e := aiModels(ctx, cfg)
		if e != nil {
			a.providerFailure(w, cfg, e)
			return
		}
		safe := make([]string, 0, len(models))
		for _, m := range models {
			if cfg.APIKey == "" || !strings.Contains(m, cfg.APIKey) {
				safe = append(safe, m)
			}
		}
		a.mu.Lock()
		same := !a.closed && a.generation == gen
		a.mu.Unlock()
		if !same {
			errJSON(w, 409, "设置已改变，请重新列出模型")
			return
		}
		if !studioAccountRecheck(w, r) {
			return
		}
		writeJSON(w, 200, map[string]any{"models": safe})
	case "test":
		e := aiTest(ctx, cfg)
		a.mu.Lock()
		grant, valid := studioAccountAction(r)
		if !valid {
			a.mu.Unlock()
			errJSON(w, 403, errStudioAccountRevoked.Error())
			return
		}
		same := !a.closed && a.generation == gen
		if same {
			a.tested = e == nil
		}
		grant()
		a.mu.Unlock()
		if !same {
			errJSON(w, 409, "设置已改变，请重新测试")
			return
		}
		if e != nil {
			a.providerFailure(w, cfg, e)
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true, "model": cfg.Model, "providerTested": true})
	case "plan":
		plan, e := aiPlan(ctx, cfg, prompt)
		if e != nil {
			a.providerFailure(w, cfg, e)
			return
		}
		if e = studioai.ValidatePlan(plan); e != nil {
			errJSON(w, 422, "模型返回的建模方案不符合安全结构要求")
			return
		}
		b, e := json.Marshal(plan)
		if e != nil || len(b) > studioai.MaxPlanBytes || aiPlanHasKey(plan, cfg.APIKey) {
			errJSON(w, 422, "模型返回的建模方案不安全或过长")
			return
		}
		id, e := studioID()
		if e != nil {
			errJSON(w, 500, "方案编号生成失败")
			return
		}
		a.mu.Lock()
		defer a.mu.Unlock()
		if a.closed || a.generation != gen {
			errJSON(w, 409, "设置已改变，请重新规划")
			return
		}
		grant, valid := studioAccountAction(r)
		if !valid {
			errJSON(w, 403, errStudioAccountRevoked.Error())
			return
		}
		a.prune(time.Now())
		if len(a.plans) >= aiMaxPlans {
			var oldest string
			var expires time.Time
			for k, v := range a.plans {
				if oldest == "" || v.Expires.Before(expires) {
					oldest, expires = k, v.Expires
				}
			}
			delete(a.plans, oldest)
		}
		p := aiStoredPlan{Plan: plan, Expires: time.Now().Add(aiPlanTTL)}
		a.plans[id] = p
		grant()
		writeJSON(w, 200, planResponse(id, p))
	}
}
func aiPlanHasKey(plan studioai.Plan, key string) bool {
	if key == "" {
		return false
	}
	if strings.Contains(plan.Name, key) || strings.Contains(plan.Description, key) {
		return true
	}
	for _, c := range plan.Components {
		if strings.Contains(c.Name, key) || strings.Contains(c.Shape, key) || strings.Contains(c.Color, key) {
			return true
		}
	}
	return false
}
func planResponse(id string, p aiStoredPlan) map[string]any {
	return map[string]any{"planID": id, "plan": p.Plan, "bounds": studioai.Bounds(p.Plan), "expires": p.Expires.UTC().Format(time.RFC3339)}
}
func (a *studioAI) planRoute(w http.ResponseWriter, r *http.Request, id string) {
	if r.Method != http.MethodGet {
		errJSON(w, 405, "不支持的方法")
		return
	}
	if !studioIDPattern.MatchString(id) {
		errJSON(w, 404, "方案不存在")
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.prune(time.Now())
	p, ok := a.plans[id]
	if !ok {
		errJSON(w, 404, "方案不存在或已过期")
		return
	}
	writeJSON(w, 200, planResponse(id, p))
}
func jobResponse(j *aiJob) map[string]any {
	out := map[string]any{"id": j.ID, "planID": j.PlanID, "bounds": j.Bounds, "state": j.State, "message": j.Message, "bytes": len(j.Data), "triangles": j.Triangles, "expires": j.Expires.UTC().Format(time.RFC3339)}
	if j.State == "ready" {
		out["previewURL"] = "/api/studio/ai/jobs/" + j.ID + "/preview"
	}
	if j.Asset != nil {
		out["asset"] = j.Asset
		out["bytes"] = j.Asset.Size
	}
	return out
}
func (a *studioAI) newJob(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		errJSON(w, 405, "不支持的方法")
		return
	}
	var in struct {
		PlanID string `json:"planID"`
	}
	if aiReadJSON(w, r, &in) != nil || !studioIDPattern.MatchString(in.PlanID) {
		errJSON(w, 400, "方案编号不正确")
		return
	}
	paths := studioAIPaths(a.root)
	if paths.worker == "" || paths.blender == "" || paths.script == "" {
		errJSON(w, 503, "未安装 Blender MCP、Blender 或可信建模脚本")
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.prune(time.Now())
	if a.closed {
		errJSON(w, 503, "AI 模块正在停止")
		return
	}
	if a.active != "" {
		errJSON(w, 429, "已有 Blender 建模任务正在执行，请等待或取消")
		return
	}
	p, ok := a.plans[in.PlanID]
	if !ok {
		errJSON(w, 404, "方案不存在或已过期")
		return
	}
	var evict string
	if len(a.jobs) >= aiMaxJobs {
		// Never evict ready, unconfirmed results without explicit action.
		var oldest string
		var expires time.Time
		for k, j := range a.jobs {
			if !j.importing && (j.State == "imported" || j.State == "failed" || j.State == "cancelled") && (oldest == "" || j.Expires.Before(expires)) {
				oldest, expires = k, j.Expires
			}
		}
		if oldest == "" {
			errJSON(w, 429, "临时模型预览已达上限，请先确认入库、取消或等待过期")
			return
		}
		evict = oldest
	}
	id, e := studioID()
	if e != nil {
		errJSON(w, 500, "任务编号生成失败")
		return
	}
	grant, valid := studioAccountAction(r)
	if !valid {
		errJSON(w, 403, errStudioAccountRevoked.Error())
		return
	}
	if evict != "" {
		delete(a.jobs, evict)
	}
	ctx, cancel := context.WithTimeout(a.ctx, 150*time.Second)
	sessionStop := context.AfterFunc(studioAccountJobContext(r), cancel)
	j := &aiJob{ID: id, PlanID: in.PlanID, Bounds: studioai.Bounds(p.Plan), State: "running", Message: "Blender MCP 正在生成模型", Expires: time.Now().Add(aiJobTTL), cancel: cancel}
	a.jobs[id] = j
	a.active = id
	a.wg.Add(1)
	out := jobResponse(j)
	grant()
	go func() {
		defer a.wg.Done()
		defer cancel()
		defer sessionStop()
		data, tri, e := studioRunMCP(ctx, paths, p.Plan)
		a.mu.Lock()
		defer a.mu.Unlock()
		if a.active == id {
			a.active = ""
		}
		j.cancel = nil
		j.Expires = time.Now().Add(aiJobTTL)
		if j.State == "cancelled" || a.closed {
			j.Data = nil
			return
		}
		if e == nil && ctx.Err() != nil {
			e = ctx.Err()
		}
		if e != nil {
			if errors.Is(ctx.Err(), context.DeadlineExceeded) {
				j.State = "failed"
				j.Message = "Blender MCP 建模超时，请简化方案后重试"
			} else {
				j.State = "failed"
				switch e.Error() {
				case "unsupported mcp protocol", "invalid mcp tools", "required mcp tool missing", "invalid mcp response", "mcp request failed", "mcp worker stopped":
					j.Message = "Blender MCP 协议初始化或工具连接失败，请核对本地组件版本"
				case "mcp output file invalid", "mcp output limits", "mcp output size or header invalid":
					j.Message = "生成模型未通过 GLB 文件或资源限制校验，请简化方案"
				case "mcp build failed":
					j.Message = "Blender 建模失败，请检查本地 Blender 与结构化建模方案"
				default:
					j.Message = "Blender MCP 生成或 GLB 质量校验失败，请检查本地安装后重试"
				}
			}
			return
		}
		j.Data, j.Triangles, j.State, j.Message = data, tri, "ready", "模型生成完成，请预览确认后入库"
		time.AfterFunc(aiJobTTL, func() {
			a.mu.Lock()
			defer a.mu.Unlock()
			if current, ok := a.jobs[id]; ok && current == j && a.active != id && !j.importing && !time.Now().Before(j.Expires) {
				j.Data = nil
				delete(a.jobs, id)
			}
		})
	}()
	writeJSON(w, 202, out)
}
func (a *studioAI) jobRoute(s *Server, w http.ResponseWriter, r *http.Request, id, action string) {
	if !studioIDPattern.MatchString(id) {
		errJSON(w, 404, "任务不存在")
		return
	}
	if action == "cancel" && r.Method == http.MethodPost && !studioFinishSmallBody(w, r) {
		return
	}
	var in struct {
		Name string `json:"name"`
	}
	if action == "import" && r.Method == http.MethodPost {
		if aiReadJSON(w, r, &in) != nil || !studioName(strings.TrimSpace(in.Name), 160) {
			errJSON(w, 400, "资产名称无效")
			return
		}
		in.Name = strings.TrimSpace(in.Name)
	}
	a.mu.Lock()
	if a.closed {
		a.mu.Unlock()
		errJSON(w, 503, "AI 模块正在停止")
		return
	}
	a.prune(time.Now())
	j, ok := a.jobs[id]
	if !ok {
		a.mu.Unlock()
		errJSON(w, 404, "任务不存在或已过期")
		return
	}
	switch {
	case action == "" && r.Method == http.MethodGet:
		out := jobResponse(j)
		a.mu.Unlock()
		writeJSON(w, 200, out)
	case action == "preview" && r.Method == http.MethodGet:
		if j.State != "ready" || j.Data == nil {
			a.mu.Unlock()
			errJSON(w, 409, "模型尚未准备好或已确认")
			return
		}
		data := j.Data
		a.mu.Unlock()
		w.Header().Set("Content-Type", "model/gltf-binary")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Security-Policy", "default-src 'none'")
		w.Header().Set("Content-Length", fmt.Sprint(len(data)))
		w.WriteHeader(200)
		_, _ = w.Write(data)
	case action == "cancel" && r.Method == http.MethodPost:
		if j.importing {
			a.mu.Unlock()
			errJSON(w, 409, "模型正在确认入库")
			return
		}
		if j.State == "imported" {
			a.mu.Unlock()
			errJSON(w, 409, "模型已经确认入库")
			return
		}
		grant, valid := studioAccountAction(r)
		if !valid {
			a.mu.Unlock()
			errJSON(w, 403, errStudioAccountRevoked.Error())
			return
		}
		if j.State == "running" || j.State == "ready" {
			j.State = "cancelled"
			j.Message = "任务已取消"
			j.Data = nil
			j.Expires = time.Now().Add(aiJobTTL)
			if j.cancel != nil {
				j.cancel()
			}
		}
		out := jobResponse(j)
		grant()
		a.mu.Unlock()
		writeJSON(w, 200, out)
	case action == "import" && r.Method == http.MethodPost:
		if j.State == "imported" {
			out := jobResponse(j)
			a.mu.Unlock()
			writeJSON(w, 200, out)
			return
		}
		if j.State != "ready" || j.importing || j.Data == nil {
			a.mu.Unlock()
			errJSON(w, 409, "模型尚未准备好或正在确认入库")
			return
		}
		if a.cfg.APIKey != "" && strings.Contains(in.Name, a.cfg.APIKey) {
			a.mu.Unlock()
			errJSON(w, 400, "资产名称不能包含 API Key")
			return
		}
		grant, valid := studioAccountAction(r)
		if !valid {
			a.mu.Unlock()
			errJSON(w, 403, errStudioAccountRevoked.Error())
			return
		}
		data := j.Data
		j.importing = true
		a.wg.Add(1)
		grant()
		a.mu.Unlock()
		defer a.wg.Done()
		// Reuse the same bounded validation, transaction, quota and audit path as
		// an explicitly uploaded GLB; only the bytes source differs.
		q := url.Values{"kind": {"model"}, "name": {in.Name}}
		upload := r.Clone(r.Context())
		upload.URL = &url.URL{Path: "/api/studio/assets", RawQuery: q.Encode()}
		upload.Body = io.NopCloser(bytes.NewReader(data))
		upload.ContentLength = int64(len(data))
		capture := &aiCapture{header: make(http.Header)}
		s.studioUpload(capture, upload)
		var asset StudioAsset
		ok := capture.status == 201 && json.Unmarshal(capture.body.Bytes(), &asset) == nil && asset.ID != ""
		a.mu.Lock()
		j.importing = false
		if ok {
			j.State = "imported"
			j.Message = "已确认入库"
			j.Asset = &asset
			j.Data = nil
			j.Expires = time.Now().Add(aiJobTTL)
		}
		out := jobResponse(j)
		a.mu.Unlock()
		if !ok {
			if capture.status >= 400 && capture.status < 600 {
				var failure struct {
					Error string `json:"error"`
				}
				if json.Unmarshal(capture.body.Bytes(), &failure) == nil && failure.Error != "" {
					errJSON(w, capture.status, failure.Error)
					return
				}
			}
			errJSON(w, 500, "模型入库失败")
			return
		}
		writeJSON(w, 201, out)
	default:
		a.mu.Unlock()
		errJSON(w, 405, "不支持的任务操作")
	}
}

type aiCapture struct {
	header http.Header
	status int
	body   bytes.Buffer
}

func (c *aiCapture) Header() http.Header { return c.header }
func (c *aiCapture) WriteHeader(status int) {
	if c.status == 0 {
		c.status = status
	}
}
func (c *aiCapture) Write(p []byte) (int, error) {
	if c.status == 0 {
		c.status = 200
	}
	return c.body.Write(p)
}

func (s *Server) studioAIRoute(w http.ResponseWriter, r *http.Request, p string) {
	// AI credentials and every generated artifact require an actual configured
	// admin token, including direct localhost; normal viewer tokens never pass.
	if !studioNamedOrRecovery(r) {
		errJSON(w, 403, "AI 建模需要登录维护账号或提供恢复口令")
		return
	}
	a := s.ai
	if a == nil {
		errJSON(w, 503, "AI 建模模块尚未启动")
		return
	}
	switch p {
	case "ai/config":
		a.configRoute(w, r)
	case "ai/models":
		a.providerRoute(w, r, "models")
	case "ai/test":
		a.providerRoute(w, r, "test")
	case "ai/plan":
		a.providerRoute(w, r, "plan")
	case "ai/jobs":
		a.newJob(w, r)
	default:
		parts := strings.Split(p, "/")
		if len(parts) == 3 && parts[0] == "ai" && parts[1] == "plans" {
			a.planRoute(w, r, parts[2])
			return
		}
		if len(parts) >= 3 && len(parts) <= 4 && parts[0] == "ai" && parts[1] == "jobs" {
			action := ""
			if len(parts) == 4 {
				action = parts[3]
			}
			a.jobRoute(s, w, r, parts[2], action)
			return
		}
		errJSON(w, 404, "AI 路由不存在")
	}
}
