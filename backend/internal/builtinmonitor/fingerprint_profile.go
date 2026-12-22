package builtinmonitor

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	pluginv1 "github.com/Wei-Shaw/sub2api/pkg/pluginapi/v1"
)

const (
	fingerprintKVNamespace  = "fingerprint"
	fingerprintPepperKey    = "pepper"
	fingerprintSchemaVer    = 1
	fingerprintMaxCacheSize = 2048
)

// DeviceProfile is a persistent, per-account simulated Linux x86_64 workstation
// profile modeled after vm2api's computer-profile.json and real PC DMI corpus.
// Hardware identifiers stay stable across proxy changes (Strategy 2A) and only
// rotate when the administrator explicitly resets the account's fingerprint.
type DeviceProfile struct {
	SchemaVersion      int    `json:"schema_version"`
	AccountID          int64  `json:"account_id"`
	FingerprintRev     int    `json:"fingerprint_rev"`
	Platform           string `json:"platform,omitempty"`
	HardwareUUID       string `json:"hardware_uuid"`
	HardwareIdentifier string `json:"hardware_identifier"`
	DeviceFingerprint  string `json:"device_fingerprint"`
	InstallationID     string `json:"installation_id"`
	Hostname           string `json:"hostname"`
	MACAddress         string `json:"mac_address"`
	MachineID          string `json:"machine_id"`
	SourceProfile      string `json:"source_profile"`
	SysVendor          string `json:"sys_vendor"`
	ProductName        string `json:"product_name"`
	CPUBrand           string `json:"cpu_brand"`
	OSID               string `json:"os_id"`
	OSName             string `json:"os_name"`
	OSVersion          string `json:"os_version"`
	KernelRelease      string `json:"kernel_release"`
	Machine            string `json:"machine"`
	Term               string `json:"term"`
	AppVersion         string `json:"app_version,omitempty"`
	Sandbox            string `json:"sandbox,omitempty"`
	CreatedAt          string `json:"created_at"`
	UpdatedAt          string `json:"updated_at"`
}

type workstationTemplate struct {
	Platform      string
	SourceProfile string
	SysVendor     string
	ProductName   string
	CPUBrand      string
	MACOUI        [3]byte
	OSID          string
	OSName        string
	OSVersion     string
	KernelRelease string
	Machine       string
	Term          string
	AppVersion    string
	Sandbox       string
	HostPrefix    string
}

// Curated Linux x86_64 physical workstation templates matching the distributions
// accepted by official Codex CLI / vm2api (ubuntu, debian, fedora) and realistic
// desktop / mini-PC / laptop hardware specs.
var codexWorkstationCorpus = []workstationTemplate{
	{
		SourceProfile: "Desktop/Dell/OptiPlex/OptiPlex 7010 SFF/D7010SFF",
		SysVendor:     "Dell Inc.",
		ProductName:   "OptiPlex SFF 7010",
		CPUBrand:      "13th Gen Intel(R) Core(TM) i5-13500",
		MACOUI:        [3]byte{0xd4, 0xbe, 0xd9},
		OSID:          "ubuntu",
		OSName:        "Ubuntu",
		OSVersion:     "24.04.2",
		KernelRelease: "6.8.0-57-generic",
		Term:          "xterm-256color",
	},
	{
		SourceProfile: "Mini Pc/Dell/OptiPlex/OptiPlex 3090 Micro/D3090MFF",
		SysVendor:     "Dell Inc.",
		ProductName:   "OptiPlex 3090 Micro",
		CPUBrand:      "Intel(R) Core(TM) i5-10500T CPU @ 2.30GHz",
		MACOUI:        [3]byte{0xf8, 0xb1, 0x56},
		OSID:          "ubuntu",
		OSName:        "Ubuntu",
		OSVersion:     "24.04.1",
		KernelRelease: "6.11.0-19-generic",
		Term:          "xterm-256color",
	},
	{
		SourceProfile: "Laptop/Lenovo/ThinkPad/ThinkPad T14 Gen 4/21HD0022US",
		SysVendor:     "LENOVO",
		ProductName:   "21HD0022US",
		CPUBrand:      "13th Gen Intel(R) Core(TM) i7-1365U",
		MACOUI:        [3]byte{0x54, 0xee, 0x75},
		OSID:          "ubuntu",
		OSName:        "Ubuntu",
		OSVersion:     "22.04.5",
		KernelRelease: "6.8.0-52-generic",
		Term:          "xterm-256color",
	},
	{
		SourceProfile: "Desktop/Lenovo/ThinkCentre/ThinkCentre M70q Gen 3/11T3004FUS",
		SysVendor:     "LENOVO",
		ProductName:   "11T3004FUS",
		CPUBrand:      "12th Gen Intel(R) Core(TM) i5-12400T",
		MACOUI:        [3]byte{0x98, 0xfa, 0x9b},
		OSID:          "debian",
		OSName:        "Debian",
		OSVersion:     "12.0.0",
		KernelRelease: "6.1.0-31-amd64",
		Term:          "xterm-256color",
	},
	{
		SourceProfile: "Desktop/HP/EliteDesk/EliteDesk 800 G6 Mini/8711",
		SysVendor:     "HP",
		ProductName:   "HP EliteDesk 800 G6 Desktop Mini PC",
		CPUBrand:      "Intel(R) Core(TM) i7-10700T CPU @ 2.00GHz",
		MACOUI:        [3]byte{0x3c, 0x52, 0x82},
		OSID:          "debian",
		OSName:        "Debian",
		OSVersion:     "12.0.0",
		KernelRelease: "6.1.0-29-amd64",
		Term:          "tmux-256color",
	},
	{
		SourceProfile: "Laptop/HP/ProBook/ProBook 450 G10/8B7C",
		SysVendor:     "HP",
		ProductName:   "HP ProBook 450 15.6 inch G10 Notebook PC",
		CPUBrand:      "13th Gen Intel(R) Core(TM) i5-1335U",
		MACOUI:        [3]byte{0xb4, 0xb5, 0x2f},
		OSID:          "ubuntu",
		OSName:        "Ubuntu",
		OSVersion:     "24.04.2",
		KernelRelease: "6.8.0-55-generic",
		Term:          "tmux-256color",
	},
	{
		SourceProfile: "Desktop/ASUS/NUC/NUC 13 Pro/NUC13ANHi5",
		SysVendor:     "ASUSTeK COMPUTER INC.",
		ProductName:   "NUC13ANHi5",
		CPUBrand:      "13th Gen Intel(R) Core(TM) i5-1340P",
		MACOUI:        [3]byte{0x48, 0x21, 0x0b},
		OSID:          "fedora",
		OSName:        "Fedora",
		OSVersion:     "41.0.0",
		KernelRelease: "6.12.15-200.fc41.x86_64",
		Term:          "xterm-256color",
	},
	{
		SourceProfile: "Laptop/Lenovo/ThinkPad/ThinkPad X1 Carbon Gen 11/21HM006KUS",
		SysVendor:     "LENOVO",
		ProductName:   "21HM006KUS",
		CPUBrand:      "13th Gen Intel(R) Core(TM) i7-1355U",
		MACOUI:        [3]byte{0x28, 0xd2, 0x44},
		OSID:          "fedora",
		OSName:        "Fedora",
		OSVersion:     "41.0.0",
		KernelRelease: "6.13.5-200.fc41.x86_64",
		Term:          "xterm-256color",
	},
	{
		SourceProfile: "Desktop/Dell/Precision/Precision 3460 SFF/0B21",
		SysVendor:     "Dell Inc.",
		ProductName:   "Precision 3460",
		CPUBrand:      "13th Gen Intel(R) Core(TM) i7-13700",
		MACOUI:        [3]byte{0x18, 0x66, 0xda},
		OSID:          "ubuntu",
		OSName:        "Ubuntu",
		OSVersion:     "24.04.2",
		KernelRelease: "6.8.0-57-generic",
		Term:          "xterm-256color",
	},
	{
		SourceProfile: "Mini Pc/Beelink/SER7/SER7 7840HS",
		SysVendor:     "AZW",
		ProductName:   "SER7",
		CPUBrand:      "AMD Ryzen 7 7840HS w/ Radeon 780M Graphics",
		MACOUI:        [3]byte{0x7c, 0x83, 0x34},
		OSID:          "ubuntu",
		OSName:        "Ubuntu",
		OSVersion:     "22.04.5",
		KernelRelease: "6.8.0-51-generic",
		Term:          "tmux-256color",
	},
	{
		SourceProfile: "Desktop/HP/ProDesk/ProDesk 400 G9 Mini/8955",
		SysVendor:     "HP",
		ProductName:   "HP Pro Mini 400 G9 Desktop PC",
		CPUBrand:      "12th Gen Intel(R) Core(TM) i5-12500T",
		MACOUI:        [3]byte{0x50, 0x65, 0xf3},
		OSID:          "debian",
		OSName:        "Debian",
		OSVersion:     "12.0.0",
		KernelRelease: "6.1.0-32-amd64",
		Term:          "xterm-256color",
	},
	{
		SourceProfile: "Laptop/Framework/Laptop 13/AMD Ryzen 7040/FRANMDCP07",
		SysVendor:     "Framework",
		ProductName:   "Laptop 13 (AMD Ryzen 7040Series)",
		CPUBrand:      "AMD Ryzen 7 7840U w/ Radeon 780M Graphics",
		MACOUI:        [3]byte{0xa0, 0x36, 0xbc},
		OSID:          "fedora",
		OSName:        "Fedora",
		OSVersion:     "41.0.0",
		KernelRelease: "6.12.13-200.fc41.x86_64",
		Term:          "tmux-256color",
	},
}

// Curated Apple Silicon macOS Codex Desktop profiles matching real Mac UA and hardware.
var codexMacOSWorkstationCorpus = []workstationTemplate{
	{
		Platform:      fingerprintPlatformMacOS,
		SourceProfile: "Laptop/Apple/MacBook Pro 14/M4 Pro/Mac16,6",
		SysVendor:     "Apple Inc.",
		ProductName:   "MacBook Pro (14-inch, Nov 2024)",
		CPUBrand:      "Apple M4 Pro",
		MACOUI:        [3]byte{0xac, 0xde, 0x48},
		OSID:          "macos",
		OSName:        "Mac OS",
		OSVersion:     "27.2.1",
		KernelRelease: "27.2.0",
		Machine:       "arm64",
		Term:          "unknown",
		AppVersion:    codexMacOSAppVersion,
		Sandbox:       "seatbelt",
		HostPrefix:    "MacBookPro-",
	},
	{
		Platform:      fingerprintPlatformMacOS,
		SourceProfile: "Laptop/Apple/MacBook Pro 16/M4 Max/Mac16,5",
		SysVendor:     "Apple Inc.",
		ProductName:   "MacBook Pro (16-inch, Nov 2024)",
		CPUBrand:      "Apple M4 Max",
		MACOUI:        [3]byte{0xf0, 0x18, 0x98},
		OSID:          "macos",
		OSName:        "Mac OS",
		OSVersion:     "27.2.1",
		KernelRelease: "27.2.0",
		Machine:       "arm64",
		Term:          "unknown",
		AppVersion:    codexMacOSAppVersion,
		Sandbox:       "seatbelt",
		HostPrefix:    "MacBook-Pro-",
	},
	{
		Platform:      fingerprintPlatformMacOS,
		SourceProfile: "Desktop/Apple/Mac mini/M4/Mac16,10",
		SysVendor:     "Apple Inc.",
		ProductName:   "Mac mini (2024)",
		CPUBrand:      "Apple M4",
		MACOUI:        [3]byte{0x3c, 0x06, 0x30},
		OSID:          "macos",
		OSName:        "Mac OS",
		OSVersion:     "27.2.0",
		KernelRelease: "27.2.0",
		Machine:       "arm64",
		Term:          "unknown",
		AppVersion:    codexMacOSAppVersion,
		Sandbox:       "seatbelt",
		HostPrefix:    "Mac-mini-",
	},
	{
		Platform:      fingerprintPlatformMacOS,
		SourceProfile: "Laptop/Apple/MacBook Air 15/M4/Mac16,13",
		SysVendor:     "Apple Inc.",
		ProductName:   "MacBook Air (15-inch, M4)",
		CPUBrand:      "Apple M4",
		MACOUI:        [3]byte{0x88, 0x66, 0x5a},
		OSID:          "macos",
		OSName:        "Mac OS",
		OSVersion:     "27.2.1",
		KernelRelease: "27.2.0",
		Machine:       "arm64",
		Term:          "unknown",
		AppVersion:    codexMacOSAppVersion,
		Sandbox:       "seatbelt",
		HostPrefix:    "MacBook-Air-",
	},
	{
		Platform:      fingerprintPlatformMacOS,
		SourceProfile: "Desktop/Apple/Mac Studio/M3 Ultra/Mac15,14",
		SysVendor:     "Apple Inc.",
		ProductName:   "Mac Studio (2025)",
		CPUBrand:      "Apple M3 Ultra",
		MACOUI:        [3]byte{0xa4, 0x83, 0xe7},
		OSID:          "macos",
		OSName:        "Mac OS",
		OSVersion:     "26.3.1",
		KernelRelease: "26.3.0",
		Machine:       "arm64",
		Term:          "unknown",
		AppVersion:    codexMacOSAppVersion,
		Sandbox:       "seatbelt",
		HostPrefix:    "Mac-Studio-",
	},
	{
		Platform:      fingerprintPlatformMacOS,
		SourceProfile: "Laptop/Apple/MacBook Pro 14/M3 Pro/Mac15,6",
		SysVendor:     "Apple Inc.",
		ProductName:   "MacBook Pro (14-inch, Nov 2023)",
		CPUBrand:      "Apple M3 Pro",
		MACOUI:        [3]byte{0xbc, 0xd0, 0x74},
		OSID:          "macos",
		OSName:        "Mac OS",
		OSVersion:     "27.1.0",
		KernelRelease: "27.1.0",
		Machine:       "arm64",
		Term:          "unknown",
		AppVersion:    codexMacOSAppVersion,
		Sandbox:       "seatbelt",
		HostPrefix:    "MacBook-Pro-",
	},
	{
		Platform:      fingerprintPlatformMacOS,
		SourceProfile: "Laptop/Apple/MacBook Air 13/M3/Mac15,12",
		SysVendor:     "Apple Inc.",
		ProductName:   "MacBook Air (13-inch, M3)",
		CPUBrand:      "Apple M3",
		MACOUI:        [3]byte{0xd0, 0x81, 0x7a},
		OSID:          "macos",
		OSName:        "Mac OS",
		OSVersion:     "26.2.0",
		KernelRelease: "26.2.0",
		Machine:       "arm64",
		Term:          "unknown",
		AppVersion:    codexMacOSAppVersion,
		Sandbox:       "seatbelt",
		HostPrefix:    "MacBook-Air-",
	},
	{
		Platform:      fingerprintPlatformMacOS,
		SourceProfile: "Desktop/Apple/Mac mini/M4 Pro/Mac16,11",
		SysVendor:     "Apple Inc.",
		ProductName:   "Mac mini (M4 Pro, 2024)",
		CPUBrand:      "Apple M4 Pro",
		MACOUI:        [3]byte{0x14, 0x7d, 0xda},
		OSID:          "macos",
		OSName:        "Mac OS",
		OSVersion:     "27.2.1",
		KernelRelease: "27.2.0",
		Machine:       "arm64",
		Term:          "unknown",
		AppVersion:    codexMacOSAppVersion,
		Sandbox:       "seatbelt",
		HostPrefix:    "Mac-mini-",
	},
}

// Curated Windows 11 x86_64 Codex Desktop workstation profiles.
var codexWindowsWorkstationCorpus = []workstationTemplate{
	{
		Platform:      fingerprintPlatformWindows,
		SourceProfile: "Laptop/Dell/XPS/XPS 15 9530/09530",
		SysVendor:     "Dell Inc.",
		ProductName:   "XPS 15 9530",
		CPUBrand:      "13th Gen Intel(R) Core(TM) i7-13700H",
		MACOUI:        [3]byte{0xd4, 0xbe, 0xd9},
		OSID:          "windows",
		OSName:        "Windows",
		OSVersion:     "10.0.26300",
		KernelRelease: "10.0.26300",
		Machine:       "x86_64",
		Term:          "unknown",
		AppVersion:    codexWindowsAppVersion,
		Sandbox:       "windows_sandbox",
		HostPrefix:    "DESKTOP-",
	},
	{
		Platform:      fingerprintPlatformWindows,
		SourceProfile: "Laptop/Lenovo/ThinkPad/ThinkPad X1 Carbon Gen 12/21KC0042US",
		SysVendor:     "LENOVO",
		ProductName:   "21KC0042US",
		CPUBrand:      "Intel(R) Core(TM) Ultra 7 155U",
		MACOUI:        [3]byte{0x54, 0xee, 0x75},
		OSID:          "windows",
		OSName:        "Windows",
		OSVersion:     "10.0.26300",
		KernelRelease: "10.0.26300",
		Machine:       "x86_64",
		Term:          "unknown",
		AppVersion:    codexWindowsAppVersion,
		Sandbox:       "windows_sandbox",
		HostPrefix:    "DESKTOP-",
	},
	{
		Platform:      fingerprintPlatformWindows,
		SourceProfile: "Desktop/ASUS/ROG/ROG Strix G16/G614JV",
		SysVendor:     "ASUSTeK COMPUTER INC.",
		ProductName:   "ROG Strix G16 G614JV",
		CPUBrand:      "14th Gen Intel(R) Core(TM) i9-14900HX",
		MACOUI:        [3]byte{0x48, 0x21, 0x0b},
		OSID:          "windows",
		OSName:        "Windows",
		OSVersion:     "10.0.26200",
		KernelRelease: "10.0.26200",
		Machine:       "x86_64",
		Term:          "unknown",
		AppVersion:    codexWindowsAppVersion,
		Sandbox:       "windows_sandbox",
		HostPrefix:    "DESKTOP-",
	},
	{
		Platform:      fingerprintPlatformWindows,
		SourceProfile: "Laptop/HP/EliteBook/EliteBook 840 G11/8C21",
		SysVendor:     "HP",
		ProductName:   "HP EliteBook 840 14 inch G11 Notebook PC",
		CPUBrand:      "Intel(R) Core(TM) Ultra 5 135U",
		MACOUI:        [3]byte{0x3c, 0x52, 0x82},
		OSID:          "windows",
		OSName:        "Windows",
		OSVersion:     "10.0.26300",
		KernelRelease: "10.0.26300",
		Machine:       "x86_64",
		Term:          "unknown",
		AppVersion:    codexWindowsAppVersion,
		Sandbox:       "windows_sandbox",
		HostPrefix:    "LAPTOP-",
	},
	{
		Platform:      fingerprintPlatformWindows,
		SourceProfile: "Desktop/MSI/PRO/PRO B650-P WIFI/MS-7D78",
		SysVendor:     "Micro-Star International Co., Ltd.",
		ProductName:   "MS-7D78",
		CPUBrand:      "AMD Ryzen 7 7800X3D 8-Core Processor",
		MACOUI:        [3]byte{0x2c, 0xf0, 0x5d},
		OSID:          "windows",
		OSName:        "Windows",
		OSVersion:     "10.0.26100",
		KernelRelease: "10.0.26100",
		Machine:       "x86_64",
		Term:          "unknown",
		AppVersion:    codexWindowsAppVersion,
		Sandbox:       "windows_sandbox",
		HostPrefix:    "DESKTOP-",
	},
	{
		Platform:      fingerprintPlatformWindows,
		SourceProfile: "Laptop/Microsoft/Surface/Surface Laptop 6/Surface_Laptop_6",
		SysVendor:     "Microsoft Corporation",
		ProductName:   "Surface Laptop 6 for Business",
		CPUBrand:      "Intel(R) Core(TM) Ultra 7 165H",
		MACOUI:        [3]byte{0x98, 0x5f, 0xd3},
		OSID:          "windows",
		OSName:        "Windows",
		OSVersion:     "10.0.26300",
		KernelRelease: "10.0.26300",
		Machine:       "x86_64",
		Term:          "unknown",
		AppVersion:    codexWindowsAppVersion,
		Sandbox:       "windows_sandbox",
		HostPrefix:    "SURFACE-",
	},
	{
		Platform:      fingerprintPlatformWindows,
		SourceProfile: "Desktop/Lenovo/Legion/Legion Tower 5/90UX0012US",
		SysVendor:     "LENOVO",
		ProductName:   "90UX0012US",
		CPUBrand:      "AMD Ryzen 9 7900 12-Core Processor",
		MACOUI:        [3]byte{0x98, 0xfa, 0x9b},
		OSID:          "windows",
		OSName:        "Windows",
		OSVersion:     "10.0.26200",
		KernelRelease: "10.0.26200",
		Machine:       "x86_64",
		Term:          "unknown",
		AppVersion:    codexWindowsAppVersion,
		Sandbox:       "windows_sandbox",
		HostPrefix:    "DESKTOP-",
	},
	{
		Platform:      fingerprintPlatformWindows,
		SourceProfile: "Laptop/ASUS/Zenbook/Zenbook 14 OLED/UX3405MA",
		SysVendor:     "ASUSTeK COMPUTER INC.",
		ProductName:   "Zenbook 14 OLED UX3405MA",
		CPUBrand:      "Intel(R) Core(TM) Ultra 7 155H",
		MACOUI:        [3]byte{0x74, 0xd0, 0x2b},
		OSID:          "windows",
		OSName:        "Windows",
		OSVersion:     "10.0.26300",
		KernelRelease: "10.0.26300",
		Machine:       "x86_64",
		Term:          "unknown",
		AppVersion:    codexWindowsAppVersion,
		Sandbox:       "windows_sandbox",
		HostPrefix:    "LAPTOP-",
	},
}

type fingerprintStore struct {
	mu          sync.Mutex
	pepper      string
	pepperSaved bool
	profiles    map[int64]*DeviceProfile
	order       []int64
}

func newFingerprintStore() *fingerprintStore {
	return &fingerprintStore{
		profiles: map[int64]*DeviceProfile{},
	}
}

func fingerprintAccountKey(accountID int64) string {
	return "acct." + strconv.FormatInt(accountID, 10)
}

func (fs *fingerprintStore) getOrCreate(ctx context.Context, host pluginv1.HostServiceClient, accountID int64) *DeviceProfile {
	return fs.getOrCreateForPlatform(ctx, host, accountID, fingerprintPlatformLinux)
}

func defaultSandboxForPlatform(platform string) string {
	switch normalizeDevicePlatform(platform) {
	case fingerprintPlatformMacOS:
		return "seatbelt"
	case fingerprintPlatformWindows:
		return "windows_sandbox"
	default:
		return "seccomp"
	}
}

func normalizeProfileSandbox(p *DeviceProfile) {
	if p == nil {
		return
	}
	plat := normalizeDevicePlatform(p.Platform)
	switch plat {
	case fingerprintPlatformWindows:
		if p.Sandbox == "" || p.Sandbox == "windows-restricted-token" {
			p.Sandbox = "windows_sandbox"
		}
	case fingerprintPlatformMacOS:
		if p.Sandbox == "" {
			p.Sandbox = "seatbelt"
		}
	default:
		if p.Sandbox == "" {
			p.Sandbox = "seccomp"
		}
	}
}

func (fs *fingerprintStore) getOrCreateForPlatform(ctx context.Context, host pluginv1.HostServiceClient, accountID int64, platform string) *DeviceProfile {
	if accountID <= 0 {
		return nil
	}
	wantPlatform := normalizeDevicePlatform(platform)
	fs.mu.Lock()
	if existing := fs.profiles[accountID]; existing != nil && normalizeDevicePlatform(existing.Platform) == wantPlatform {
		cp := *existing
		normalizeProfileSandbox(&cp)
		fs.mu.Unlock()
		return &cp
	}
	fs.mu.Unlock()

	var storedRev int
	if host != nil {
		kvCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
		resp, err := host.KVGet(kvCtx, &pluginv1.KVGetRequest{
			Namespace: fingerprintKVNamespace,
			Key:       fingerprintAccountKey(accountID),
		})
		cancel()
		if err == nil && resp.GetFound() {
			var stored DeviceProfile
			if json.Unmarshal(resp.GetValue(), &stored) == nil && stored.valid() {
				if stored.Platform == "" {
					stored.Platform = fingerprintPlatformLinux
				}
				storedRev = stored.FingerprintRev
				if normalizeDevicePlatform(stored.Platform) == wantPlatform {
					normalizeProfileSandbox(&stored)
					fs.cachePut(&stored)
					cp := stored
					return &cp
				}
			}
		}
	}

	pepper := fs.ensurePepper(ctx, host)
	now := time.Now().UTC().Format(time.RFC3339)
	rev := 1
	if storedRev >= 1 {
		rev = storedRev
	}
	derived := deriveDeviceProfileForPlatform(pepper, accountID, rev, wantPlatform, now)
	fs.saveToKV(ctx, host, derived)
	fs.cachePut(derived)
	cp := *derived
	return &cp
}

// bindPreGeneratedProfile persists a pre-auth DeviceProfile under a newly created
// account ID so the exact device identity used during OAuth authorization stays
// bound for all subsequent Forward and probe traffic.
func (fs *fingerprintStore) bindPreGeneratedProfile(ctx context.Context, host pluginv1.HostServiceClient, accountID int64, src *DeviceProfile) (*DeviceProfile, error) {
	if accountID <= 0 || src == nil {
		return nil, fmt.Errorf("设备指纹档案无效")
	}
	bound := *src
	bound.AccountID = accountID
	if bound.FingerprintRev < 1 {
		bound.FingerprintRev = 1
	}
	bound.Platform = normalizeDevicePlatform(bound.Platform)
	normalizeProfileSandbox(&bound)
	now := time.Now().UTC().Format(time.RFC3339)
	if bound.CreatedAt == "" {
		bound.CreatedAt = now
	}
	bound.UpdatedAt = now
	if !bound.valid() {
		return nil, fmt.Errorf("预生成设备指纹档案不完整")
	}
	if host != nil {
		data, err := json.Marshal(&bound)
		if err != nil {
			return nil, err
		}
		kvCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
		_, err = host.KVSet(kvCtx, &pluginv1.KVSetRequest{
			Namespace: fingerprintKVNamespace,
			Key:       fingerprintAccountKey(accountID),
			Value:     data,
		})
		cancel()
		if err != nil {
			return nil, fmt.Errorf("保存设备指纹失败：%w", err)
		}
	}
	fs.cachePut(&bound)
	cp := bound
	return &cp, nil
}

func (fs *fingerprintStore) reset(ctx context.Context, host pluginv1.HostServiceClient, accountID int64) (*DeviceProfile, error) {
	return fs.resetForPlatform(ctx, host, accountID, fingerprintPlatformLinux)
}

func (fs *fingerprintStore) resetForPlatform(ctx context.Context, host pluginv1.HostServiceClient, accountID int64, platform string) (*DeviceProfile, error) {
	if accountID <= 0 {
		return nil, fmt.Errorf("账号 ID 无效")
	}
	wantPlatform := normalizeDevicePlatform(platform)
	current := fs.getOrCreateForPlatform(ctx, host, accountID, wantPlatform)
	nextRev := 2
	if current != nil && current.FingerprintRev >= 1 {
		nextRev = current.FingerprintRev + 1
	}
	pepper := fs.ensurePepper(ctx, host)
	now := time.Now().UTC().Format(time.RFC3339)
	next := deriveDeviceProfileForPlatform(pepper, accountID, nextRev, wantPlatform, now)
	if host != nil {
		data, err := json.Marshal(next)
		if err != nil {
			return nil, err
		}
		kvCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
		_, err = host.KVSet(kvCtx, &pluginv1.KVSetRequest{
			Namespace: fingerprintKVNamespace,
			Key:       fingerprintAccountKey(accountID),
			Value:     data,
		})
		cancel()
		if err != nil {
			return nil, fmt.Errorf("保存设备指纹失败：%w", err)
		}
	}
	fs.cachePut(next)
	cp := *next
	return &cp, nil
}

func (fs *fingerprintStore) ensurePepper(ctx context.Context, host pluginv1.HostServiceClient) string {
	fs.mu.Lock()
	if fs.pepper != "" && (fs.pepperSaved || host == nil) {
		p := fs.pepper
		fs.mu.Unlock()
		return p
	}
	fs.mu.Unlock()

	if host != nil {
		kvCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
		resp, err := host.KVGet(kvCtx, &pluginv1.KVGetRequest{
			Namespace: fingerprintKVNamespace,
			Key:       fingerprintPepperKey,
		})
		cancel()
		if err == nil && resp.GetFound() {
			if p := strings.TrimSpace(string(resp.GetValue())); len(p) >= 32 {
				fs.mu.Lock()
				fs.pepper = p
				fs.pepperSaved = true
				fs.mu.Unlock()
				return p
			}
		}
	}

	fs.mu.Lock()
	if fs.pepper == "" {
		buf := make([]byte, 32)
		_, _ = rand.Read(buf)
		fs.pepper = hex.EncodeToString(buf)
	}
	p := fs.pepper
	fs.mu.Unlock()

	if host != nil {
		kvCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
		_, err := host.KVSet(kvCtx, &pluginv1.KVSetRequest{
			Namespace: fingerprintKVNamespace,
			Key:       fingerprintPepperKey,
			Value:     []byte(p),
		})
		cancel()
		if err == nil {
			fs.mu.Lock()
			fs.pepperSaved = true
			fs.mu.Unlock()
		}
	}
	return p
}

func (fs *fingerprintStore) saveToKV(ctx context.Context, host pluginv1.HostServiceClient, p *DeviceProfile) {
	if host == nil || p == nil {
		return
	}
	data, err := json.Marshal(p)
	if err != nil {
		return
	}
	kvCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	_, _ = host.KVSet(kvCtx, &pluginv1.KVSetRequest{
		Namespace: fingerprintKVNamespace,
		Key:       fingerprintAccountKey(p.AccountID),
		Value:     data,
	})
}

func (fs *fingerprintStore) cachePut(p *DeviceProfile) {
	if p == nil || p.AccountID <= 0 {
		return
	}
	fs.mu.Lock()
	defer fs.mu.Unlock()
	cp := *p
	if _, exists := fs.profiles[p.AccountID]; !exists {
		if len(fs.order) >= fingerprintMaxCacheSize {
			oldest := fs.order[0]
			fs.order = fs.order[1:]
			delete(fs.profiles, oldest)
		}
		fs.order = append(fs.order, p.AccountID)
	}
	fs.profiles[p.AccountID] = &cp
}

func (p *DeviceProfile) valid() bool {
	if p == nil || p.AccountID <= 0 || p.FingerprintRev < 1 {
		return false
	}
	if !looksLikeUUID(p.InstallationID) || !looksLikeUUID(p.HardwareUUID) {
		return false
	}
	if p.OSID == "" || p.OSName == "" || p.OSVersion == "" || p.Term == "" {
		return false
	}
	return true
}

// deriveDeviceProfile deterministically builds a self-consistent Linux workstation
// profile from (pepper, accountID, rev) using HMAC-SHA256 / SHA-256.
func deriveDeviceProfile(pepper string, accountID int64, rev int, nowISO string) *DeviceProfile {
	return deriveDeviceProfileForPlatform(pepper, accountID, rev, fingerprintPlatformLinux, nowISO)
}

// deriveDeviceProfileForPlatform deterministically builds a self-consistent
// workstation profile for Linux, macOS, or Windows. Linux seeds remain identical
// to v0.5.107 so existing Linux accounts keep their hardware IDs on upgrade.
func deriveDeviceProfileForPlatform(pepper string, accountID int64, rev int, platform string, nowISO string) *DeviceProfile {
	if rev < 1 {
		rev = 1
	}
	plat := normalizeDevicePlatform(platform)
	seed := fmt.Sprintf("acct-%d:v%d", accountID, rev)
	corpus := codexWorkstationCorpus
	switch plat {
	case fingerprintPlatformMacOS:
		seed += ":macos"
		corpus = codexMacOSWorkstationCorpus
	case fingerprintPlatformWindows:
		seed += ":windows"
		corpus = codexWindowsWorkstationCorpus
	}
	pickDigest := hmacSHA256(pepper, "kin-corpus-v1|"+seed)
	tpl := corpus[int(pickDigest[0])%len(corpus)]

	hwUUID := formatUUIDv4(hmacSHA256(pepper, "kin-hw-uuid-v1|"+seed))
	machineBytes := hmacSHA256(pepper, "kin-machine-id-v1|"+seed)
	machineID := hex.EncodeToString(machineBytes[:16])

	macTail := hmacSHA256(pepper, "kin-mac-v1|"+seed)
	mac := fmt.Sprintf("%02x:%02x:%02x:%02x:%02x:%02x",
		tpl.MACOUI[0], tpl.MACOUI[1], tpl.MACOUI[2],
		macTail[0], macTail[1], macTail[2],
	)

	hostHex := hex.EncodeToString(hmacSHA256(pepper, "kin-host-v1|"+seed)[:4])
	hostname := "ws-" + hostHex
	switch plat {
	case fingerprintPlatformMacOS:
		prefix := tpl.HostPrefix
		if prefix == "" {
			prefix = "MacBookPro-"
		}
		hostname = prefix + hostHex[:4] + ".local"
	case fingerprintPlatformWindows:
		prefix := tpl.HostPrefix
		if prefix == "" {
			prefix = "DESKTOP-"
		}
		hostname = prefix + strings.ToUpper(hostHex[:7])
	}

	sysSerial := strings.ToUpper(hex.EncodeToString(hmacSHA256(pepper, "kin-sys-sn-v1|"+seed)[:6]))
	boardSerial := strings.ToUpper(hex.EncodeToString(hmacSHA256(pepper, "kin-board-sn-v1|"+seed)[:8]))

	hwIDHex := hex.EncodeToString(hmacSHA256("kin-hw-id-v1", fmt.Sprintf("%s|%s|%s|%s", hwUUID, sysSerial, boardSerial, mac)))
	hardwareIdentifier := formatUUIDHex(hwIDHex[:32])

	fpSum := sha256.Sum256([]byte(fmt.Sprintf("kin-dev-fp-v1|%s|%s|%s|%s|%s|%s",
		hwUUID, machineID, mac, sysSerial, boardSerial, tpl.SourceProfile)))
	deviceFingerprint := hex.EncodeToString(fpSum[:])

	installationID := formatUUIDv4(hmacSHA256("kin-install-id-v1", pepper+"|"+seed+"|"+hwUUID))

	machine := tpl.Machine
	if machine == "" {
		machine = "x86_64"
	}

	sandbox := tpl.Sandbox
	if sandbox == "" {
		sandbox = defaultSandboxForPlatform(plat)
	}
	return &DeviceProfile{
		SchemaVersion:      fingerprintSchemaVer,
		AccountID:          accountID,
		FingerprintRev:     rev,
		Platform:           plat,
		HardwareUUID:       hwUUID,
		HardwareIdentifier: hardwareIdentifier,
		DeviceFingerprint:  deviceFingerprint,
		InstallationID:     installationID,
		Hostname:           hostname,
		MACAddress:         mac,
		MachineID:          machineID,
		SourceProfile:      tpl.SourceProfile,
		SysVendor:          tpl.SysVendor,
		ProductName:        tpl.ProductName,
		CPUBrand:           tpl.CPUBrand,
		OSID:               tpl.OSID,
		OSName:             tpl.OSName,
		OSVersion:          tpl.OSVersion,
		KernelRelease:      tpl.KernelRelease,
		Machine:            machine,
		Term:               tpl.Term,
		AppVersion:         tpl.AppVersion,
		Sandbox:            sandbox,
		CreatedAt:          nowISO,
		UpdatedAt:          nowISO,
	}
}

func hmacSHA256(key, data string) []byte {
	m := hmac.New(sha256.New, []byte(key))
	_, _ = m.Write([]byte(data))
	return m.Sum(nil)
}

func formatUUIDv4(raw []byte) string {
	var b [16]byte
	copy(b[:], raw[:16])
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return formatUUIDHex(hex.EncodeToString(b[:]))
}

func formatUUIDHex(hex32 string) string {
	return hex32[0:8] + "-" + hex32[8:12] + "-" + hex32[12:16] + "-" + hex32[16:20] + "-" + hex32[20:32]
}

func looksLikeUUID(s string) bool {
	s = strings.TrimSpace(s)
	if len(s) != 36 {
		return false
	}
	for i := 0; i < 36; i++ {
		c := s[i]
		switch i {
		case 8, 13, 18, 23:
			if c != '-' {
				return false
			}
		default:
			if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')) {
				return false
			}
		}
	}
	return true
}

func randomUUIDv4() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	return formatUUIDv4(b[:])
}

// randomUUIDv7 generates an RFC 9562 time-ordered UUIDv7 matching official Codex
// Desktop / CLI session_id, thread_id, turn_id and x-client-request-id format.
func randomUUIDv7() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	ms := uint64(time.Now().UnixMilli())
	b[0] = byte(ms >> 40)
	b[1] = byte(ms >> 32)
	b[2] = byte(ms >> 24)
	b[3] = byte(ms >> 16)
	b[4] = byte(ms >> 8)
	b[5] = byte(ms)
	b[6] = (b[6] & 0x0f) | 0x70
	b[8] = (b[8] & 0x3f) | 0x80
	return formatUUIDHex(hex.EncodeToString(b[:]))
}
