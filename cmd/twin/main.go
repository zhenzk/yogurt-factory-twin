// 酸奶工厂 3D 数字孪生薄后端（Go 版 v1.5.0）
// 接口与 Python 版 v1.4.0 完全兼容；前端 JS/GLB/配置不动。
// 并发：net/http 每连接 goroutine、模拟发布独立 goroutine、写操作互斥锁、优雅关闭。
package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"

	_ "modernc.org/sqlite"
)

const (
	Version       = "1.5.0" // legacy sample API version, preserved for compatibility
	StudioVersion = "1.5.0"
	SeedVersion   = "3"
)

var startTime = time.Now()

type Server struct {
	root         string
	studioDemo   bool
	studioMock   *studioMockHTTP
	studioMQTT   studioMQTTState
	runtimeCache studioRuntimeCache
	ai           *studioAI
	db           *sql.DB
	writeMu      sync.Mutex // 配置写操作串行化，读并发走 WAL
	sim          *SimBroker
	glbMu        sync.Mutex
	glbMem       map[string][]byte
	qualityCache studioModelQualityCache
	accountsOnce sync.Once
	accounts     *studioAccountState
	telemetryMu  sync.Mutex
	telemetry    *studioTelemetryState
}

func main() {
	host := flag.String("host", envOr("HOST", "127.0.0.1"), "监听地址")
	port := flag.Int("port", envInt("PORT", 8080), "端口")
	dbPath := flag.String("db", os.Getenv("TWIN_DB"), "SQLite 数据库文件路径")
	rootFlag := flag.String("root", os.Getenv("TWIN_ROOT"), "静态文件根目录")
	flag.Parse()

	root := resolveRoot(*rootFlag)
	if *dbPath == "" {
		*dbPath = filepath.Join(root, "data", "twin.db")
	}
	// Preflight an existing database through a read-only connection before WAL or legacy seeding.
	if info, statErr := os.Stat(*dbPath); statErr == nil {
		if !info.Mode().IsRegular() {
			log.Fatal("database must be a regular file")
		}
		readonly, dsnErr := studioFileDSN(*dbPath, "mode=ro&_pragma=busy_timeout(5000)")
		if dsnErr != nil {
			log.Fatal(dsnErr)
		}
		preflight, openErr := sql.Open("sqlite", readonly)
		if openErr != nil {
			log.Fatal(openErr)
		}
		checkErr := studioCheckSchemaVersion(preflight)
		if checkErr == nil {
			checkErr = studioRequireRecoveryForExistingAccounts(preflight)
		}
		_ = preflight.Close()
		if checkErr != nil {
			log.Fatal("database schema preflight: ", checkErr)
		}
	} else if !os.IsNotExist(statErr) {
		log.Fatal("database path unavailable: ", statErr)
	}
	if err := os.MkdirAll(filepath.Dir(*dbPath), 0o755); err != nil {
		log.Fatal(err)
	}
	dsn, dsnErr := studioFileDSN(*dbPath, "_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_pragma=synchronous(NORMAL)")
	if dsnErr != nil {
		log.Fatal(dsnErr)
	}
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		log.Fatal(err)
	}
	db.SetMaxOpenConns(8)
	s := &Server{root: root, db: db, glbMem: map[string][]byte{}, studioDemo: strings.EqualFold(strings.TrimSpace(os.Getenv("TWIN_STUDIO_MODE")), "demo")}
	if s.studioDemo {
		s.sim = NewSimBroker(s)
		var mockErr error
		s.studioMock, mockErr = newStudioMockHTTP(os.Getenv("TWIN_STUDIO_MOCK_HTTP_PORT"))
		if mockErr != nil {
			log.Fatal(mockErr)
		}
	}
	if err := studioCheckSchemaVersion(db); err != nil {
		log.Fatal("database schema check: ", err)
	}
	if err := s.initStudio(); err != nil {
		log.Fatal("init studio: ", err)
	}
	if err := studioRequireRecoveryForExistingAccounts(db); err != nil {
		log.Fatal(err)
	}
	if err := s.initDB(); err != nil {
		log.Fatal("init db: ", err)
	}
	if err := s.seedStudioDemo(); err != nil {
		log.Printf("optional teaching example unavailable; existing factory service continues: %v", err)
	}
	// Alarm evaluation + history sampling for published factories.
	// TWIN_TELEMETRY_SAMPLE_SEC=0 disables the sampler.
	s.startTelemetrySampler()
	s.ai = newStudioAI(root)
	// AI settings persist in SQLite (encrypted key) and reload on restart;
	// TWIN_AI_API_KEY env overrides for ephemeral-disk hosts like Render free.
	s.ai.restorePersistedConfig(db)
	// Only the private production instance may also restore local encrypted settings.
	if !s.studioDemo && !isRender() {
		privateConfig := newStudioLocalConfigStore(*dbPath)
		s.ai.restoreLocalConfig(privateConfig)
		s.restoreLocalMQTTConfig(privateConfig)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/", s.route)
	srv := &http.Server{
		Addr:              fmt.Sprintf("%s:%d", *host, *port),
		Handler:           mux,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       90 * time.Second,
		MaxHeaderBytes:    32 << 10,
		IdleTimeout:       120 * time.Second,
	}
	go func() {
		fmt.Printf("Studio v%s (Go) schema=%d mode=%s: http://%s:%d/platform.html\n", StudioVersion, studioSchemaVersion, s.studioModeName(), *host, *port)
		fmt.Printf("SQLite: %s\n", *dbPath)
		if s.studioDemo {
			fmt.Printf("演示示例: http://%s:%d/index.html\n", *host, *port)
		}
		fmt.Printf("鉴权模式 authMode=%s\n", authMode())
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatal(err)
		}
	}()
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	<-stop
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = srv.Shutdown(ctx)
	s.stopTelemetrySampler()
	s.studioMQTT.close()
	if s.ai != nil {
		s.ai.close()
	}
	if s.studioMock != nil {
		s.studioMock.close()
	}
	_ = db.Close()
	fmt.Println("已停止")
}

func envOr(k, d string) string {
	if v := strings.TrimSpace(os.Getenv(k)); v != "" {
		return v
	}
	return d
}
func envInt(k string, d int) int {
	var n int
	if _, err := fmt.Sscanf(os.Getenv(k), "%d", &n); err == nil && n > 0 {
		return n
	}
	return d
}
func resolveRoot(flagRoot string) string {
	cands := []string{}
	if flagRoot != "" {
		// Explicit deployment roots must be honored, even if files are missing; never fall back to another directory.
		abs, err := filepath.Abs(flagRoot)
		if err != nil {
			return flagRoot
		}
		return abs
	}
	if cwd, err := os.Getwd(); err == nil {
		cands = append(cands, cwd)
	}
	if exe, err := os.Executable(); err == nil {
		cands = append(cands, filepath.Dir(exe))
	}
	for _, c := range cands {
		if _, err := os.Stat(filepath.Join(c, "index.html")); err == nil {
			abs, _ := filepath.Abs(c)
			return abs
		}
	}
	abs, _ := filepath.Abs(cands[0])
	return abs
}

func writeJSON(w http.ResponseWriter, status int, obj any) {
	body, _ := json.Marshal(obj)
	h := w.Header()
	h.Set("Content-Type", "application/json; charset=utf-8")
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("X-Frame-Options", "SAMEORIGIN")
	h.Set("Referrer-Policy", "no-referrer")
	w.WriteHeader(status)
	_, _ = w.Write(body)
}
func errJSON(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]any{"ok": false, "error": msg})
}

// studioFileDSN encodes Windows and Linux paths without letting path characters become DSN options.
func studioFileDSN(path, query string) (string, error) {
	abs, e := filepath.Abs(path)
	if e != nil {
		return "", e
	}
	p := filepath.ToSlash(abs)
	if runtime.GOOS == "windows" && !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	u := url.URL{Scheme: "file", Path: p, RawQuery: query}
	return u.String(), nil
}
