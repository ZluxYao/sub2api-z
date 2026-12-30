package reauthruntimez

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

// sub2api-z: 托管本地无浏览器 2FA 登录 Worker 运行包管理器。
// 支持三种模式：
// 1. 外部模式（external）：检测到显式环境变量 SUB2API_CREDENTIAL_WORKER_TOKEN，由独立进程/systemd 接入；
// 2. 本地覆盖目录（override）：设置了 SUB2API_REAUTH_RUNTIME_DIR，直接监督该目录内的 python + worker.py；
// 3. 自动托管模式（managed，默认）：Linux amd64/arm64 首次使用时从 ZluxYao/sub2api-z Release 自动下载
//    并 SHA-256 校验 sub2api-reauth_<ver>_linux_<arch>.tar.gz，解压自检后监督子进程运行。

const (
	defaultReleaseRepo = "ZluxYao/sub2api-z"
	githubBaseURL      = "https://github.com/"
	githubAPIBaseURL   = "https://api.github.com/"
	maxArchiveBytes    = 256 << 20
	maxExtractedBytes  = 768 << 20
)

var semverTagPattern = regexp.MustCompile(`^\d+\.\d+\.\d+(?:-[0-9A-Za-z.-]+)?$`)

type Status struct {
	Mode        string `json:"mode"`                   // managed | override | external
	State       string `json:"state"`                  // idle | preparing | running | unavailable | stopped
	Reason      string `json:"reason,omitempty"`       // machine reason code
	Message     string `json:"message,omitempty"`      // human-readable diagnostic
	RuntimeDir  string `json:"runtime_dir,omitempty"`  // active prepared runtime directory (non-secret)
	Version     string `json:"version,omitempty"`      // matched release version
	Concurrency int    `json:"concurrency,omitempty"`  // configured worker concurrency
	StartedAt   int64  `json:"started_at,omitempty"`   // unix ms when worker started
}

type Manager struct {
	mu          sync.Mutex
	status      Status
	root        string
	overrideDir string
	version     string
	releaseRepo string
	baseURL     string
	token       string
	concurrency int
	ctx         context.Context
	cancel      context.CancelFunc
	done        chan struct{}
	started     bool
	retryAt     time.Time
	client      *http.Client
}

type Options struct {
	Root        string
	OverrideDir string
	Version     string
	ReleaseRepo string
	BaseURL     string
	Token       string
	External    bool
	Concurrency int
}

func New(opts Options) *Manager {
	root := strings.TrimSpace(opts.Root)
	if root == "" {
		root = filepath.Join(os.TempDir(), "sub2api-z-reauth-runtime")
	}
	root, _ = filepath.Abs(root)
	overrideDir := strings.TrimSpace(opts.OverrideDir)
	if overrideDir != "" {
		overrideDir, _ = filepath.Abs(overrideDir)
	}
	version := strings.TrimPrefix(strings.TrimSpace(opts.Version), "v")
	repo := strings.TrimSpace(opts.ReleaseRepo)
	if repo == "" {
		repo = defaultReleaseRepo
	}
	conc := opts.Concurrency
	if conc < 1 {
		conc = 2
	}
	if conc > 8 {
		conc = 8
	}
	mode := "managed"
	if opts.External {
		mode = "external"
	} else if overrideDir != "" {
		mode = "override"
	}
	ctx, cancel := context.WithCancel(context.Background())
	return &Manager{
		root:        root,
		overrideDir: overrideDir,
		version:     version,
		releaseRepo: repo,
		baseURL:     strings.TrimRight(strings.TrimSpace(opts.BaseURL), "/"),
		token:       strings.TrimSpace(opts.Token),
		concurrency: conc,
		ctx:         ctx,
		cancel:      cancel,
		client:      &http.Client{Timeout: 5 * time.Minute},
		status: Status{
			Mode:        mode,
			State:       "idle",
			Version:     version,
			Concurrency: conc,
		},
	}
}

func (m *Manager) Status() Status {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.status
}

func (m *Manager) SetConcurrency(n int) {
	if n < 1 {
		n = 1
	}
	if n > 8 {
		n = 8
	}
	m.mu.Lock()
	m.concurrency = n
	m.status.Concurrency = n
	m.mu.Unlock()
}

func (m *Manager) set(state, reason, msg string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if state == "running" {
		m.status.StartedAt = time.Now().UnixMilli()
	}
	m.status.State = state
	m.status.Reason = reason
	m.status.Message = msg
}

// Ensure starts preparing/supervising the managed local worker asynchronously.
// Calling Ensure on external mode is a no-op.
func (m *Manager) Ensure() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.status.Mode == "external" {
		return
	}
	if m.started || m.ctx.Err() != nil {
		return
	}
	if time.Now().Before(m.retryAt) {
		return
	}
	if m.overrideDir == "" {
		if runtime.GOOS != "linux" || (runtime.GOARCH != "amd64" && runtime.GOARCH != "arm64") {
			m.status.State = "unavailable"
			m.status.Reason = "unsupported_platform"
			m.status.Message = "当前平台不支持自动下载 Linux 便携运行包，可通过 SUB2API_REAUTH_RUNTIME_DIR 指定本地目录或改用远程登录接口"
			return
		}
		if !semverTagPattern.MatchString(m.version) {
			m.status.State = "unavailable"
			m.status.Reason = "release_required"
			m.status.Message = "开发版未绑定正式 Release 标签，请部署正式发版二进制或设置 SUB2API_REAUTH_RUNTIME_DIR"
			return
		}
	}
	m.started = true
	m.status.State = "preparing"
	m.status.Reason = ""
	m.status.Message = "正在准备本地 2FA 登录运行环境…"
	m.done = make(chan struct{})
	go m.run()
}

// EnsureNow resets any retry backoff so a manual UI "启动本地 Worker" click retries immediately.
func (m *Manager) EnsureNow() {
	m.mu.Lock()
	m.retryAt = time.Time{}
	m.mu.Unlock()
	m.Ensure()
}

func (m *Manager) Stop() {
	m.cancel()
	m.mu.Lock()
	done := m.done
	m.mu.Unlock()
	if done != nil {
		<-done
	}
}

func (m *Manager) run() {
	defer func() {
		m.mu.Lock()
		m.started = false
		m.retryAt = time.Now().Add(45 * time.Second)
		close(m.done)
		m.mu.Unlock()
	}()

	prepCtx, prepCancel := context.WithTimeout(m.ctx, 10*time.Minute)
	dir, err := m.prepare(prepCtx)
	prepCancel()
	if err != nil {
		m.set("unavailable", "runtime_install_failed", err.Error())
		return
	}

	m.mu.Lock()
	m.status.RuntimeDir = dir
	conc := m.concurrency
	m.mu.Unlock()

	pythonBin := filepath.Join(dir, "python")
	if _, statErr := os.Stat(pythonBin); statErr != nil {
		pythonBin = "python3"
	}
	nodeBin := filepath.Join(dir, "node")
	if _, statErr := os.Stat(nodeBin); statErr != nil {
		nodeBin = "node"
	}
	workerScript := filepath.Join(dir, "worker.py")

	cmd := exec.CommandContext(m.ctx, pythonBin, workerScript)
	cmd.Dir = dir
	cmd.Env = []string{
		"PATH=/usr/local/bin:/usr/bin:/bin",
		"LANG=C.UTF-8",
		"PYTHONDONTWRITEBYTECODE=1",
		"PYTHONUNBUFFERED=1",
		"SUB2API_BASE_URL=" + m.baseURL,
		"SUB2API_CREDENTIAL_WORKER_TOKEN=" + m.token,
		"SUB2API_CREDENTIAL_WORKER_ID=managed-" + fmt.Sprintf("%d-%d", os.Getpid(), time.Now().UnixNano()),
		"SUB2API_CREDENTIAL_WORKER_CONCURRENCY=" + strconv.Itoa(conc),
		"TOSUB2_ROOT=" + filepath.Join(dir, "tosub2"),
		"TOSUB2_PYTHON=" + pythonBin,
		"NODE_EXECUTABLE=" + nodeBin,
	}
	// Never leak worker output into main server journal.
	cmd.Stdout = io.Discard
	cmd.Stderr = io.Discard
	configureProcess(cmd)

	if err := cmd.Start(); err != nil {
		m.set("unavailable", "worker_start_failed", "本地 Worker 启动失败："+err.Error())
		return
	}
	m.set("running", "", "本地无浏览器 Worker 运行中")
	_ = cmd.Wait()
	if m.ctx.Err() != nil {
		m.set("stopped", "", "本地 Worker 已停止")
	} else {
		m.set("unavailable", "worker_exited", "本地 Worker 进程意外退出，稍后自动拉起")
	}
}

func (m *Manager) prepare(ctx context.Context) (string, error) {
	if m.overrideDir != "" {
		workerScript := filepath.Join(m.overrideDir, "worker.py")
		if _, err := os.Stat(workerScript); err != nil {
			return "", fmt.Errorf("未找到本地运行目录脚本 %s", workerScript)
		}
		return m.overrideDir, nil
	}

	tag := "v" + m.version
	dir := filepath.Join(m.root, m.version+"-linux-"+runtime.GOARCH)
	if info, err := os.Stat(filepath.Join(dir, "ready")); err == nil && info.Mode().IsRegular() {
		return dir, nil
	}
	if err := os.MkdirAll(m.root, 0700); err != nil {
		return "", fmt.Errorf("创建运行包目录失败: %w", err)
	}

	assetName := fmt.Sprintf("sub2api-reauth_%s_linux_%s.tar.gz", m.version, runtime.GOARCH)
	digest, err := m.fetchReleaseDigest(ctx, tag, assetName)
	if err != nil {
		return "", err
	}
	downloadURL := githubBaseURL + m.releaseRepo + "/releases/download/" + tag + "/" + assetName
	archive, err := m.httpGet(ctx, downloadURL, maxArchiveBytes)
	if err != nil {
		return "", fmt.Errorf("下载运行包失败: %w", err)
	}
	sum := sha256.Sum256(archive)
	if hex.EncodeToString(sum[:]) != digest {
		return "", errors.New("运行包 SHA-256 校验不匹配")
	}

	tmp, err := os.MkdirTemp(m.root, ".prepare-")
	if err != nil {
		return "", err
	}
	defer func() { _ = os.RemoveAll(tmp) }()

	if err := extractTarGz(archive, tmp); err != nil {
		return "", fmt.Errorf("解压运行包失败: %w", err)
	}
	check := exec.CommandContext(ctx, filepath.Join(tmp, "python"), filepath.Join(tmp, "worker.py"), "--check")
	check.Dir = tmp
	check.Env = []string{
		"PATH=/usr/bin:/bin",
		"LANG=C.UTF-8",
		"PYTHONDONTWRITEBYTECODE=1",
		"SUB2API_CREDENTIAL_WORKER_TOKEN=" + m.token,
		"TOSUB2_ROOT=" + filepath.Join(tmp, "tosub2"),
		"NODE_EXECUTABLE=" + filepath.Join(tmp, "node"),
	}
	configureProcess(check)
	if err := check.Run(); err != nil {
		return "", errors.New("运行包自检失败（--check 未通过）")
	}
	if err := os.WriteFile(filepath.Join(tmp, "ready"), []byte(digest+"\n"), 0600); err != nil {
		return "", err
	}
	if err := os.Rename(tmp, dir); err != nil {
		if _, statErr := os.Stat(filepath.Join(dir, "ready")); statErr != nil {
			return "", err
		}
	}
	return dir, nil
}

func (m *Manager) fetchReleaseDigest(ctx context.Context, tag, assetName string) (string, error) {
	apiURL := githubAPIBaseURL + "repos/" + m.releaseRepo + "/releases/tags/" + tag
	body, err := m.httpGet(ctx, apiURL, 4<<20)
	if err == nil {
		var rel struct {
			Assets []struct {
				Name   string `json:"name"`
				Digest string `json:"digest"`
			} `json:"assets"`
		}
		if json.Unmarshal(body, &rel) == nil {
			for _, a := range rel.Assets {
				if a.Name == assetName {
					d := strings.TrimPrefix(strings.TrimSpace(a.Digest), "sha256:")
					if len(d) == 64 {
						if _, decErr := hex.DecodeString(d); decErr == nil {
							return strings.ToLower(d), nil
						}
					}
				}
			}
		}
	}
	// Fallback: check accompanying <assetName>.sha256 file on the same Release.
	shaURL := githubBaseURL + m.releaseRepo + "/releases/download/" + tag + "/" + assetName + ".sha256"
	raw, shaErr := m.httpGet(ctx, shaURL, 16<<10)
	if shaErr != nil {
		return "", fmt.Errorf("未找到 Release %s 的运行包 %s（请等待 GitHub Actions 完成构建）", tag, assetName)
	}
	fields := strings.Fields(string(raw))
	if len(fields) == 0 || len(fields[0]) != 64 {
		return "", errors.New("运行包 .sha256 文件格式无效")
	}
	if _, decErr := hex.DecodeString(fields[0]); decErr != nil {
		return "", errors.New("运行包 .sha256 哈希无效")
	}
	return strings.ToLower(fields[0]), nil
}

func (m *Manager) httpGet(ctx context.Context, rawURL string, limit int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "sub2api-z/"+m.version)
	resp, err := m.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, errors.New("下载内容超过体积上限")
	}
	return data, nil
}
