package service

import (
	"bytes"
	"context"
	"crypto/md5"
	_ "embed"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"io"
	"math"
	"net/http"
	"os"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/timezone"
	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
	"golang.org/x/image/vector"
)

// sub2api-z: 全池付费账号 30 天降智/正常全景时间轴（按 套餐·地区 分组 + 全池实时正常率/日产额双轴图）及纯 Go PNG 渲染。

const (
	panoramaFlickerThreshold = time.Hour // < 1h short degraded flicker shown in amber, >= 1h shown in red
	panoramaDefaultDays      = 30
	wecomImageMaxBytes       = 2 * 1024 * 1024 // WeCom image webhook 2MB limit
)

// AccountLifecyclePanoramaAccount represents one paid account row in the 30-day panorama.
type AccountLifecyclePanoramaAccount struct {
	AccountID      int64                                `json:"account_id"`
	AccountName    string                               `json:"account_name"`
	PlanType       string                               `json:"plan_type"`
	Region         string                               `json:"region"`
	MonitorStatus  string                               `json:"monitor_status"`
	NormalRatio    float64                              `json:"normal_ratio"`
	StandardCost   float64                              `json:"standard_cost"`
	FirstMonitorAt *time.Time                           `json:"first_monitor_at,omitempty"`
	Segments       []AccountLifecycleDegradationSegment `json:"segments"`
}

// AccountLifecyclePanoramaGroup groups paid accounts by (PlanType, Region).
type AccountLifecyclePanoramaGroup struct {
	Key          string                            `json:"key"`
	PlanType     string                            `json:"plan_type"`
	PlanLabel    string                            `json:"plan_label"`
	Region       string                            `json:"region"`
	TotalCount   int                               `json:"total_count"`
	NormalCount  int                               `json:"normal_count"`
	NormalRate   float64                           `json:"normal_rate"`
	Accounts     []AccountLifecyclePanoramaAccount `json:"accounts"`
}

// AccountLifecyclePanoramaRatePoint is one sampled point on the pool real-time normal rate curve.
type AccountLifecyclePanoramaRatePoint struct {
	At             time.Time `json:"at"`
	NormalRate     float64   `json:"normal_rate"`
	NormalCount    int       `json:"normal_count"`
	MonitoredCount int       `json:"monitored_count"`
}

// AccountLifecyclePanoramaDailyCost is one calendar day's total paid-pool standard cost.
type AccountLifecyclePanoramaDailyCost struct {
	Date         string  `json:"date"`
	Label        string  `json:"label"`
	StandardCost float64 `json:"standard_cost"`
}

// AccountLifecyclePanoramaData holds the complete structured panorama dataset for UI and PNG export.
type AccountLifecyclePanoramaData struct {
	WindowStart       time.Time                           `json:"window_start"`
	WindowEnd         time.Time                           `json:"window_end"`
	Days              int                                 `json:"days"`
	TotalAccounts     int                                 `json:"total_accounts"`
	CurrentNormalRate float64                             `json:"current_normal_rate"`
	PeakNormalRate    float64                             `json:"peak_normal_rate"`
	PeakAt            *time.Time                          `json:"peak_at,omitempty"`
	Groups            []AccountLifecyclePanoramaGroup     `json:"groups"`
	RateSeries        []AccountLifecyclePanoramaRatePoint `json:"rate_series"`
	DailyCosts        []AccountLifecyclePanoramaDailyCost `json:"daily_costs"`
}

// BuildPanoramaData organizes paid accounts into (Plan, Region) groups and computes the real-time normal rate series.
func BuildPanoramaData(
	accounts []AccountLifecyclePanoramaAccount,
	dailyCosts []AccountLifecyclePanoramaDailyCost,
	days int,
	now time.Time,
) *AccountLifecyclePanoramaData {
	if days <= 0 || days > 90 {
		days = panoramaDefaultDays
	}
	loc := timezone.Location()
	localNow := now.In(loc)
	endDay := time.Date(localNow.Year(), localNow.Month(), localNow.Day(), 0, 0, 0, 0, loc)
	windowStart := endDay.AddDate(0, 0, -(days - 1))
	windowEnd := localNow
	if !windowEnd.After(windowStart) {
		windowEnd = windowStart.Add(24 * time.Hour)
	}

	// Filter strictly to paid plans (defensive double-check; excludes free / api / empty).
	paid := make([]AccountLifecyclePanoramaAccount, 0, len(accounts))
	for _, a := range accounts {
		normPlan := NormalizeLifecyclePlan(a.PlanType)
		if !IsLifecyclePaidPlan(normPlan) {
			continue
		}
		a.PlanType = normPlan
		a.Region = normalizePanoramaRegion(a.Region)
		// Compute normal ratio inside the window & earliest monitor timestamp.
		var normSec, degSec float64
		for i, seg := range a.Segments {
			if seg.Start.IsZero() {
				continue
			}
			if a.FirstMonitorAt == nil || seg.Start.Before(*a.FirstMonitorAt) {
				t := seg.Start.UTC()
				a.FirstMonitorAt = &t
			}
			sEnd := resolveLifecycleSegmentEnd(a.Segments, i, nil, windowEnd.UTC())
			oStart := seg.Start
			if windowStart.After(oStart) {
				oStart = windowStart
			}
			oEnd := sEnd
			if windowEnd.Before(oEnd) {
				oEnd = windowEnd
			}
			if oEnd.After(oStart) {
				dur := oEnd.Sub(oStart).Seconds()
				if seg.State == "degraded" {
					degSec += dur
				} else {
					normSec += dur
				}
			}
		}
		if normSec+degSec > 0 {
			a.NormalRatio = math.Round(normSec*1000/(normSec+degSec)) / 10
		}
		paid = append(paid, a)
	}

	// Group strictly by (PlanType, Region) so every region stays together inside each plan tier.
	groupMap := make(map[string]*AccountLifecyclePanoramaGroup)
	for _, a := range paid {
		key := a.PlanType + "::" + a.Region
		g, ok := groupMap[key]
		if !ok {
			g = &AccountLifecyclePanoramaGroup{
				Key:       key,
				PlanType:  a.PlanType,
				PlanLabel: FormatLifecyclePlanLabel(a.PlanType),
				Region:    a.Region,
			}
			groupMap[key] = g
		}
		g.Accounts = append(g.Accounts, a)
		g.TotalCount++
		if a.MonitorStatus == AccountMonitorStatusNormal {
			g.NormalCount++
		}
	}

	groups := make([]AccountLifecyclePanoramaGroup, 0, len(groupMap))
	for _, g := range groupMap {
		if g.TotalCount > 0 {
			g.NormalRate = math.Round(float64(g.NormalCount)*1000/float64(g.TotalCount)) / 10
		}
		// Inside each (Plan, Region) group: currently normal first, then higher normal ratio, then account name ASC.
		sort.Slice(g.Accounts, func(i, j int) bool {
			ni := g.Accounts[i].MonitorStatus == AccountMonitorStatusNormal
			nj := g.Accounts[j].MonitorStatus == AccountMonitorStatusNormal
			if ni != nj {
				return ni
			}
			if g.Accounts[i].NormalRatio != g.Accounts[j].NormalRatio {
				return g.Accounts[i].NormalRatio > g.Accounts[j].NormalRatio
			}
			return strings.ToLower(g.Accounts[i].AccountName) < strings.ToLower(g.Accounts[j].AccountName)
		})
		groups = append(groups, *g)
	}

	// Sort groups: Plan rank DESC (Pro 500 -> Pro 200 -> Pro 100 -> Plus -> Team -> Go),
	// then within each plan: Region count DESC ("其他" always last), then region name ASC.
	sort.Slice(groups, func(i, j int) bool {
		ri := LifecyclePlanRank(groups[i].PlanType)
		rj := LifecyclePlanRank(groups[j].PlanType)
		if ri != rj {
			return ri > rj
		}
		oi := groups[i].Region == "其他"
		oj := groups[j].Region == "其他"
		if oi != oj {
			return !oi
		}
		if groups[i].TotalCount != groups[j].TotalCount {
			return groups[i].TotalCount > groups[j].TotalCount
		}
		return groups[i].Region < groups[j].Region
	})

	// Sample pool real-time normal rate every 4 hours across the window.
	const step = 4 * time.Hour
	rateSeries := make([]AccountLifecyclePanoramaRatePoint, 0, days*6+2)
	var peakRate float64
	var peakAt *time.Time
	for t := windowStart; !t.After(windowEnd); t = t.Add(step) {
		pt := samplePoolNormalRateAt(paid, t, windowEnd.UTC())
		if pt.MonitoredCount > 0 {
			rateSeries = append(rateSeries, pt)
			if pt.NormalRate > peakRate {
				peakRate = pt.NormalRate
				cp := pt.At
				peakAt = &cp
			}
		}
	}
	// Ensure exact final point at windowEnd is included.
	if len(rateSeries) == 0 || windowEnd.Sub(rateSeries[len(rateSeries)-1].At) > 15*time.Minute {
		pt := samplePoolNormalRateAt(paid, windowEnd, windowEnd.UTC())
		if pt.MonitoredCount > 0 {
			rateSeries = append(rateSeries, pt)
			if pt.NormalRate > peakRate {
				peakRate = pt.NormalRate
				cp := pt.At
				peakAt = &cp
			}
		}
	}
	var currentRate float64
	if len(rateSeries) > 0 {
		currentRate = rateSeries[len(rateSeries)-1].NormalRate
	}

	return &AccountLifecyclePanoramaData{
		WindowStart:       windowStart.UTC(),
		WindowEnd:         windowEnd.UTC(),
		Days:              days,
		TotalAccounts:     len(paid),
		CurrentNormalRate: currentRate,
		PeakNormalRate:    peakRate,
		PeakAt:            peakAt,
		Groups:            groups,
		RateSeries:        rateSeries,
		DailyCosts:        dailyCosts,
	}
}

func normalizePanoramaRegion(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" || s == "-" || strings.EqualFold(s, "unknown") {
		return "其他"
	}
	return s
}

func samplePoolNormalRateAt(accounts []AccountLifecyclePanoramaAccount, sampleAt, nowCap time.Time) AccountLifecyclePanoramaRatePoint {
	t := sampleAt.UTC()
	var monitored, normal int
	for _, a := range accounts {
		if len(a.Segments) == 0 {
			continue
		}
		if a.FirstMonitorAt == nil || t.Before(*a.FirstMonitorAt) {
			continue
		}
		// Find active segment covering t.
		state := ""
		for i, seg := range a.Segments {
			if seg.Start.IsZero() {
				continue
			}
			sEnd := resolveLifecycleSegmentEnd(a.Segments, i, nil, nowCap)
			if !t.Before(seg.Start) && !t.After(sEnd) {
				state = seg.State
				break
			}
		}
		if state == "" {
			// Fallback to last known segment started before t.
			for i := len(a.Segments) - 1; i >= 0; i-- {
				if !a.Segments[i].Start.IsZero() && !a.Segments[i].Start.After(t) {
					state = a.Segments[i].State
					break
				}
			}
		}
		if state == "" {
			continue
		}
		monitored++
		if state != "degraded" {
			normal++
		}
	}
	rate := 0.0
	if monitored > 0 {
		rate = math.Round(float64(normal)*1000/float64(monitored)) / 10
	}
	return AccountLifecyclePanoramaRatePoint{
		At:             t,
		NormalRate:     rate,
		NormalCount:    normal,
		MonitoredCount: monitored,
	}
}

// --- Pure Go High-DPI PNG Renderer ---

//go:embed fonts/panorama_cjk_subset_z.ttf
var embeddedPanoramaCJKFont []byte

var (
	panoramaFontMu      sync.Mutex
	panoramaFont        *opentype.Font
	panoramaHasCJK      bool
	panoramaUsingSystem bool
)

func loadEmbeddedPanoramaCJKFont() (*opentype.Font, error) {
	if len(embeddedPanoramaCJKFont) == 0 {
		return nil, fmt.Errorf("embedded CJK font is empty")
	}
	return opentype.Parse(embeddedPanoramaCJKFont)
}

func loadPanoramaFont() (*opentype.Font, bool) {
	panoramaFontMu.Lock()
	defer panoramaFontMu.Unlock()
	// Once a full system CJK font is loaded, reuse it without re-probing disk.
	if panoramaFont != nil && panoramaUsingSystem {
		return panoramaFont, true
	}
	candidates := []string{}
	if custom := strings.TrimSpace(os.Getenv("SUB2API_PANORAMA_FONT")); custom != "" {
		candidates = append(candidates, custom)
	}
	// Prefer full system CJK fonts when installed (supports arbitrary custom region names).
	candidates = append(candidates,
		"/usr/share/fonts/opentype/noto/NotoSansCJK-Regular.ttc",
		"/usr/share/fonts/noto-cjk/NotoSansCJK-Regular.ttc",
		"/usr/share/fonts/truetype/noto/NotoSansCJK-Regular.ttc",
		"/usr/share/fonts/truetype/wqy/wqy-zenhei.ttc",
		"/usr/share/fonts/truetype/wqy/wqy-microhei.ttc",
		"/usr/share/fonts/opentype/source-han-sans/SourceHanSansCN-Regular.otf",
		"/System/Library/Fonts/Hiragino Sans GB.ttc",
		"/System/Library/Fonts/STHeiti Medium.ttc",
		"/Library/Fonts/Arial Unicode.ttf",
	)
	for _, path := range candidates {
		raw, err := os.ReadFile(path)
		if err != nil || len(raw) == 0 {
			continue
		}
		if f, err := opentype.Parse(raw); err == nil {
			panoramaFont = f
			panoramaHasCJK = true
			panoramaUsingSystem = true
			return panoramaFont, true
		}
		if col, err := opentype.ParseCollection(raw); err == nil && col.NumFonts() > 0 {
			if f, fErr := col.Font(0); fErr == nil {
				panoramaFont = f
				panoramaHasCJK = true
				panoramaUsingSystem = true
				return panoramaFont, true
			}
		}
	}
	// Built-in SIL OFL Noto Sans SC subset: guarantees crisp Chinese PNGs on bare Linux/Docker servers.
	if panoramaFont != nil && panoramaHasCJK {
		return panoramaFont, true
	}
	if f, err := loadEmbeddedPanoramaCJKFont(); err == nil {
		panoramaFont = f
		panoramaHasCJK = true
		return panoramaFont, true
	}
	if f, err := opentype.Parse(goregular.TTF); err == nil {
		panoramaFont = f
		panoramaHasCJK = false
	}
	return panoramaFont, panoramaHasCJK
}

func makeFace(f *opentype.Font, size float64) font.Face {
	if f == nil {
		return nil
	}
	face, err := opentype.NewFace(f, &opentype.FaceOptions{
		Size:    size,
		DPI:     72,
		Hinting: font.HintingFull,
	})
	if err != nil {
		return nil
	}
	return face
}

func regionASCIILabel(region string) string {
	switch region {
	case "美区":
		return "US"
	case "智利":
		return "CL"
	case "菲区":
		return "PH"
	case "加拿大":
		return "CA"
	case "日本", "日区":
		return "JP"
	case "新加坡":
		return "SG"
	case "韩国":
		return "KR"
	case "台湾":
		return "TW"
	case "香港":
		return "HK"
	case "英国", "英区":
		return "UK"
	case "欧区":
		return "EU"
	case "其他":
		return "Other"
	default:
		// Strip non-ASCII if needed
		var b strings.Builder
		for _, r := range region {
			if r < 128 {
				b.WriteRune(r)
			}
		}
		if b.Len() > 0 {
			return b.String()
		}
		return "Region"
	}
}

// RenderPanoramaPNG renders the paid-only 30-day panorama + dual-axis rate/cost chart into crisp PNG bytes.
func RenderPanoramaPNG(data *AccountLifecyclePanoramaData) ([]byte, error) {
	if data == nil {
		return nil, fmt.Errorf("nil panorama data")
	}
	f, hasCJK := loadPanoramaFont()
	return renderPanoramaPNGWithFont(data, f, hasCJK)
}

func renderPanoramaPNGWithFont(data *AccountLifecyclePanoramaData, f *opentype.Font, hasCJK bool) ([]byte, error) {
	titleFace := makeFace(f, 24)
	subFace := makeFace(f, 15)
	labelFace := makeFace(f, 14)
	smallFace := makeFace(f, 13)
	for _, fc := range []font.Face{titleFace, subFace, labelFace, smallFace} {
		if fc != nil {
			defer func(c font.Face) { _ = c.Close() }(fc)
		}
	}

	const (
		width        = 1760
		plotLeft     = 285
		plotRight    = 1665
		plotWidth    = plotRight - plotLeft
		headerHeight = 112
		midGap       = 84 // Clear space between top swimlanes & bottom chart for date ticks + bottom legend
		bottomHeight = 290
		footerPad    = 58
	)

	// Calculate dynamic row height so chart stays crisp whether 15 accounts or 120 accounts.
	totalRows := data.TotalAccounts
	if totalRows < 1 {
		totalRows = 1
	}
	rowH := 10
	rowGap := 2
	groupPad := 10
	switch {
	case totalRows <= 25:
		rowH = 18
		rowGap = 4
		groupPad = 14
	case totalRows <= 50:
		rowH = 13
		rowGap = 3
		groupPad = 12
	case totalRows <= 95:
		rowH = 9
		rowGap = 2
		groupPad = 10
	default:
		rowH = 7
		rowGap = 1
		groupPad = 8
	}

	swimlaneHeight := 0
	if len(data.Groups) == 0 {
		swimlaneHeight = 120
	} else {
		for _, g := range data.Groups {
			swimlaneHeight += len(g.Accounts)*(rowH+rowGap) + groupPad
		}
		if swimlaneHeight < 140 {
			swimlaneHeight = 140
		}
	}

	topY0 := headerHeight
	topY1 := topY0 + swimlaneHeight
	botY0 := topY1 + midGap
	botY1 := botY0 + bottomHeight
	height := botY1 + footerPad

	img := image.NewRGBA(image.Rect(0, 0, width, height))
	// Pure crisp white background
	draw.Draw(img, img.Bounds(), &image.Uniform{color.RGBA{255, 255, 255, 255}}, image.Point{}, draw.Src)

	// Color palette
	cInk := color.RGBA{17, 24, 39, 255}
	cSub := color.RGBA{71, 85, 105, 255}
	cMuted := color.RGBA{148, 163, 184, 255}
	cGrid := color.RGBA{226, 232, 240, 255}
	cDivider := color.RGBA{203, 213, 225, 255}
	cPlanDivider := color.RGBA{148, 163, 184, 255}
	cGreen := color.RGBA{16, 185, 129, 255}   // Normal
	cRed := color.RGBA{239, 68, 68, 255}      // Degraded >= 1h
	cAmber := color.RGBA{245, 158, 11, 255}   // Short flicker < 1h
	cEmpty := color.RGBA{241, 245, 249, 255}  // Not yet monitored
	cBlue := color.RGBA{29, 78, 216, 255}          // Bold cobalt blue normal rate line
	cBlueFill := color.NRGBA{37, 99, 235, 22}      // Ultra-light blue tint so amber bars stay vivid
	cCostBar := color.NRGBA{245, 158, 11, 105}     // Warm amber daily paid output bars (high contrast!)
	cCostBarTop := color.RGBA{217, 119, 6, 255}    // Crisp amber top cap
	cAmberText := color.RGBA{180, 83, 9, 255}      // Right Y-axis warm amber labels
	cAlertBand := color.NRGBA{254, 202, 202, 55}   // Subtle soft rose highlight band for recent drop

	loc := timezone.Location()
	wStart := data.WindowStart.In(loc)
	wEnd := data.WindowEnd.In(loc)
	totalSpan := wEnd.Sub(wStart).Seconds()
	if totalSpan <= 0 {
		totalSpan = 86400
	}
	timeToX := func(t time.Time) int {
		frac := t.In(loc).Sub(wStart).Seconds() / totalSpan
		if frac < 0 {
			frac = 0
		}
		if frac > 1 {
			frac = 1
		}
		return plotLeft + int(math.Round(frac*float64(plotWidth)))
	}

	// Title
	title := fmt.Sprintf("Paid Pool %d-Day IQ Panorama (%d accounts, 1 row = 1 account)", data.Days, data.TotalAccounts)
	if hasCJK {
		title = fmt.Sprintf("全池 %d 个付费账号近 %d 天降智 / 正常全景时间轴（每行 = 1 个账号）", data.TotalAccounts, data.Days)
	}
	drawTextCentered(img, titleFace, title, width/2, 42, cInk)

	// Legend row centered below title
	legendItems := []struct {
		col   color.RGBA
		label string
	}{
		{cGreen, ternaryStr(hasCJK, "正常", "Normal")},
		{cRed, ternaryStr(hasCJK, "深度降智 (≥1h)", "Degraded (>=1h)")},
		{cAmber, ternaryStr(hasCJK, "短闪断 (<1h)", "Flicker (<1h)")},
		{cEmpty, ternaryStr(hasCJK, "尚未进入监控", "Not Yet Monitored")},
	}
	legendY := 76
	totalLegendW := 0
	for _, it := range legendItems {
		totalLegendW += 26 + measureText(subFace, it.label) + 34
	}
	lx := (width - totalLegendW) / 2
	for _, it := range legendItems {
		fillRect(img, lx, legendY-11, lx+20, legendY+1, it.col)
		if it.col == cEmpty {
			strokeRect(img, lx, legendY-11, lx+20, legendY+1, cDivider)
		}
		drawTextLeft(img, subFace, it.label, lx+26, legendY, cSub)
		lx += 26 + measureText(subFace, it.label) + 34
	}

	// Recent 5-day highlight band (when current rate is below peak by >= 15%)
	if data.PeakNormalRate-data.CurrentNormalRate >= 15 && data.Days >= 7 {
		alertStart := wEnd.AddDate(0, 0, -5)
		ax0 := timeToX(alertStart)
		blendRect(img, ax0, topY0, plotRight, topY1, cAlertBand)
		blendRect(img, ax0, botY0, plotRight, botY1, cAlertBand)
	}

	// Compute clear date ticks (every 2 or 3 days + exact end day)
	dayTicks := computePanoramaDateTicks(wStart, wEnd)
	for _, dt := range dayTicks {
		x := timeToX(dt)
		drawVLineDashed(img, x, topY0, topY1, cGrid)
		drawVLineDashed(img, x, botY0, botY1, cGrid)
		// Prominent date tick labels BOTH right below top panel AND below bottom panel!
		lbl := dt.Format("01-02")
		fillRect(img, x, topY1, x+1, topY1+6, cSub)
		drawTextCentered(img, smallFace, lbl, x, topY1+22, cSub)
		fillRect(img, x, botY1, x+1, botY1+6, cSub)
		drawTextCentered(img, smallFace, lbl, x, botY1+22, cSub)
	}

	// Render Top Panel swimlanes grouped by (Plan, Region)
	curY := topY0 + 4
	prevPlan := ""
	for gi, g := range data.Groups {
		if gi > 0 {
			divCol := cDivider
			if g.PlanType != prevPlan {
				divCol = cPlanDivider
			}
			fillRect(img, plotLeft-18, curY-groupPad/2, plotRight, curY-groupPad/2+1, divCol)
		}
		prevPlan = g.PlanType
		gStartY := curY
		for _, acct := range g.Accounts {
			y0 := curY
			y1 := curY + rowH
			// Base "not yet monitored" track
			fillRect(img, plotLeft, y0, plotRight, y1, cEmpty)
			for si, seg := range acct.Segments {
				if seg.Start.IsZero() {
					continue
				}
				sEnd := resolveLifecycleSegmentEnd(acct.Segments, si, nil, data.WindowEnd)
				if sEnd.Before(data.WindowStart) || seg.Start.After(data.WindowEnd) {
					continue
				}
				x0 := timeToX(seg.Start)
				x1 := timeToX(sEnd)
				if x1 <= x0 {
					x1 = x0 + 2
				}
				if x1 > plotRight {
					x1 = plotRight
				}
				col := cGreen
				if seg.State == "degraded" {
					if sEnd.Sub(seg.Start) < panoramaFlickerThreshold {
						col = cAmber
					} else {
						col = cRed
					}
				}
				fillRect(img, x0, y0, x1, y1, col)
			}
			curY += rowH + rowGap
		}
		gMidY := (gStartY + curY - rowGap) / 2
		// Left group label with current normal rate
		regionText := g.Region
		var groupLabel string
		if hasCJK {
			groupLabel = fmt.Sprintf("%s · %s (%d · 正常 %.0f%%)", g.PlanLabel, regionText, g.TotalCount, g.NormalRate)
		} else {
			groupLabel = fmt.Sprintf("%s · %s (%d · %.0f%% OK)", g.PlanLabel, regionASCIILabel(regionText), g.TotalCount, g.NormalRate)
		}
		// Subtle tick mark next to group label
		fillRect(img, plotLeft-6, gMidY, plotLeft, gMidY+1, cSub)
		drawTextRight(img, labelFace, groupLabel, plotLeft-12, gMidY+5, cInk)
		curY += groupPad
	}
	if len(data.Groups) == 0 {
		emptyMsg := ternaryStr(hasCJK, "暂无付费账号监控数据", "No monitored paid accounts")
		drawTextCentered(img, subFace, emptyMsg, (plotLeft+plotRight)/2, (topY0+topY1)/2, cMuted)
	}
	// Top panel crisp axes
	fillRect(img, plotLeft, topY0, plotLeft+1, topY1, cSub)
	fillRect(img, plotLeft, topY1, plotRight, topY1+1, cSub)

	// --- Render Bottom Panel: Dual-Axis Normal Rate (%) + Daily Paid Output ($) ---
	// Horizontal grid lines (0%, 25%, 50%, 75%, 100%)
	for _, pct := range []int{0, 25, 50, 75, 100} {
		y := botY1 - int(math.Round(float64(pct)/100.0*float64(bottomHeight)))
		if pct > 0 {
			drawHLineDashed(img, plotLeft, plotRight, y, cGrid)
		}
		fillRect(img, plotLeft-5, y, plotLeft, y+1, cSub)
		drawTextRight(img, smallFace, fmt.Sprintf("%d%%", pct), plotLeft-10, y+4, cSub)
	}

	// Daily paid standard cost bars on right Y-axis (exact 1:1 scale + average output reference line)
	todayKey := wEnd.Format("2006-01-02")
	maxCost := 0.0
	sumCost := 0.0
	costDays := 0
	for _, dc := range data.DailyCosts {
		if dc.StandardCost > maxCost {
			maxCost = dc.StandardCost
		}
		// Exclude incomplete current day from average daily output so midnight slivers don't distort 日均.
		if dc.StandardCost > 0 && dc.Date != todayKey {
			sumCost += dc.StandardCost
			costDays++
		}
	}
	avgCost := 0.0
	if costDays > 0 {
		avgCost = sumCost / float64(costDays)
	}
	if maxCost > 0 {
		// Round axis ceiling with ~12% headroom so bars align 1:1 with the right $ axis
		costCeil := niceAxisCeil(maxCost * 1.12)
		for _, frac := range []float64{0, 0.5, 1.0} {
			y := botY1 - int(math.Round(frac*float64(bottomHeight)))
			fillRect(img, plotRight, y, plotRight+5, y+1, cAmberText)
			drawTextLeft(img, smallFace, fmt.Sprintf("$%.0f", costCeil*frac), plotRight+10, y+4, cAmberText)
		}
		for _, dc := range data.DailyCosts {
			if dc.StandardCost <= 0 {
				continue
			}
			dStart, err := time.ParseInLocation("2006-01-02", dc.Date, loc)
			if err != nil {
				continue
			}
			dEnd := dStart.AddDate(0, 0, 1)
			bx0 := timeToX(dStart) + 2
			bx1 := timeToX(dEnd) - 2
			// Skip unreadable <4px sliver right after midnight for today's partial day
			if dc.Date == todayKey && bx1-bx0 < 4 {
				continue
			}
			if bx1 <= bx0 {
				bx1 = bx0 + 3
			}
			bh := int(math.Round((dc.StandardCost / costCeil) * float64(bottomHeight)))
			if bh < 2 {
				bh = 2
			}
			if bh > bottomHeight {
				bh = bottomHeight
			}
			blendRect(img, bx0, botY1-bh, bx1, botY1, cCostBar)
			fillRect(img, bx0, botY1-bh, bx1, botY1-bh+2, cCostBarTop)
		}
		// Average daily paid output horizontal reference dashed line
		if avgCost > 0 {
			avgY := botY1 - int(math.Round((avgCost/costCeil)*float64(bottomHeight)))
			if avgY >= botY0+6 && avgY <= botY1-6 {
				drawHLineDashed(img, plotLeft, plotRight, avgY, cAmberText)
				drawHLineDashed(img, plotLeft, plotRight, avgY+1, cAmberText)
				avgTag := ternaryStr(hasCJK,
					fmt.Sprintf("日均 $%.0f", avgCost),
					fmt.Sprintf("Avg $%.0f", avgCost),
				)
				tagW := measureText(smallFace, avgTag) + 12
				tx0 := plotLeft + 8
				tx1 := tx0 + tagW
				ty1 := avgY - 4
				ty0 := ty1 - 18
				if ty0 < botY0+4 {
					ty0 = avgY + 5
					ty1 = ty0 + 18
				}
				fillRect(img, tx0, ty0, tx1, ty1, color.RGBA{254, 243, 199, 255})
				strokeRect(img, tx0, ty0, tx1, ty1, cCostBarTop)
				drawTextCentered(img, smallFace, avgTag, (tx0+tx1)/2, ty1-4, cAmberText)
			}
		}
	}

	// Pool real-time normal rate area fill + anti-aliased line
	if len(data.RateSeries) >= 2 {
		pts := make([]image.Point, 0, len(data.RateSeries))
		for _, p := range data.RateSeries {
			x := timeToX(p.At)
			y := botY1 - int(math.Round(p.NormalRate/100.0*float64(bottomHeight)))
			pts = append(pts, image.Pt(x, y))
		}
		drawAreaUnderPolyline(img, pts, botY1, cBlueFill)
		drawPolylineAA(img, pts, 3.6, cBlue)

		// Peak marker
		if data.PeakAt != nil {
			px := timeToX(*data.PeakAt)
			py := botY1 - int(math.Round(data.PeakNormalRate/100.0*float64(bottomHeight)))
			drawFilledCircle(img, px, py, 6, cGreen)
			peakLbl := ternaryStr(hasCJK,
				fmt.Sprintf("峰值 %.1f%% (%s)", data.PeakNormalRate, data.PeakAt.In(loc).Format("01-02")),
				fmt.Sprintf("Peak %.1f%% (%s)", data.PeakNormalRate, data.PeakAt.In(loc).Format("01-02")),
			)
			labelY := py - 12
			if labelY < botY0+18 {
				labelY = py + 22
			}
			drawTextCentered(img, labelFace, peakLbl, clampInt(px, plotLeft+110, plotRight-110), labelY, color.RGBA{5, 150, 105, 255})
		}
		// Current marker
		lastPt := pts[len(pts)-1]
		drawFilledCircle(img, lastPt.X, lastPt.Y, 6, cRed)
		curLbl := ternaryStr(hasCJK,
			fmt.Sprintf("当前 %.1f%%", data.CurrentNormalRate),
			fmt.Sprintf("Now %.1f%%", data.CurrentNormalRate),
		)
		curLabelY := lastPt.Y - 12
		if curLabelY < botY0+18 {
			curLabelY = lastPt.Y + 22
		}
		drawTextRight(img, labelFace, curLbl, lastPt.X-10, curLabelY, color.RGBA{220, 38, 38, 255})
	}

	// Bottom panel legend placed cleanly ABOVE the chart frame so it never collides with 100% rate peaks
	botLegend := ternaryStr(hasCJK, "深蓝折线：全池付费实时正常率 (%)（左轴）   ·   暖橙柱：每日付费产额 ($)（右轴）", "Blue Line: Paid Pool Normal Rate (%)   ·   Amber Bars: Daily Paid Output ($)")
	drawTextRight(img, smallFace, botLegend, plotRight, botY0-12, cSub)
	fillRect(img, plotLeft, botY0, plotLeft+1, botY1, cSub)
	fillRect(img, plotLeft, botY1, plotRight, botY1+1, cSub)

	// Footer axis range caption
	axisFooter := ternaryStr(hasCJK,
		fmt.Sprintf("监控日期：%s 至 %s（北京时间 · 仅含付费套餐账号）", wStart.Format("2006-01-02"), wEnd.Format("2006-01-02")),
		fmt.Sprintf("Window: %s to %s (Beijing Time · Paid Accounts Only)", wStart.Format("2006-01-02"), wEnd.Format("2006-01-02")),
	)
	drawTextCentered(img, smallFace, axisFooter, (plotLeft+plotRight)/2, botY1+46, cSub)

	var buf bytes.Buffer
	enc := png.Encoder{CompressionLevel: png.BestCompression}
	if err := enc.Encode(&buf, img); err != nil {
		return nil, fmt.Errorf("encode panorama png: %w", err)
	}
	return buf.Bytes(), nil
}

func computePanoramaDateTicks(start, end time.Time) []time.Time {
	loc := start.Location()
	d0 := time.Date(start.Year(), start.Month(), start.Day(), 0, 0, 0, 0, loc)
	dEnd := time.Date(end.Year(), end.Month(), end.Day(), 0, 0, 0, 0, loc)
	// Right after midnight (<6h into today), anchor the last tick on yesterday (the rightmost complete bar)
	// so today's date label isn't stamped directly under yesterday's bar.
	if end.Sub(dEnd) < 6*time.Hour && dEnd.After(d0) {
		dEnd = dEnd.AddDate(0, 0, -1)
	}
	totalDays := int(math.Round(dEnd.Sub(d0).Hours()/24.0)) + 1
	stepDays := 3
	if totalDays <= 14 {
		stepDays = 2
	} else if totalDays > 45 {
		stepDays = 5
	}
	ticks := make([]time.Time, 0, 16)
	for d := d0; !d.After(dEnd); d = d.AddDate(0, 0, stepDays) {
		ticks = append(ticks, d)
	}
	if len(ticks) == 0 || dEnd.Sub(ticks[len(ticks)-1]) >= 24*time.Hour {
		if len(ticks) > 0 && dEnd.Sub(ticks[len(ticks)-1]) < 48*time.Hour {
			ticks = ticks[:len(ticks)-1]
		}
		ticks = append(ticks, dEnd)
	}
	return ticks
}

func niceAxisCeil(v float64) float64 {
	if v <= 10 {
		return 10
	}
	mag := math.Pow(10, math.Floor(math.Log10(v)))
	norm := v / mag
	switch {
	case norm <= 1.2:
		return 1.2 * mag
	case norm <= 1.5:
		return 1.5 * mag
	case norm <= 2:
		return 2 * mag
	case norm <= 2.5:
		return 2.5 * mag
	case norm <= 3:
		return 3 * mag
	case norm <= 4:
		return 4 * mag
	case norm <= 5:
		return 5 * mag
	case norm <= 6:
		return 6 * mag
	case norm <= 8:
		return 8 * mag
	default:
		return 10 * mag
	}
}

func ternaryStr(cond bool, a, b string) string {
	if cond {
		return a
	}
	return b
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func fillRect(img *image.RGBA, x0, y0, x1, y1 int, col color.RGBA) {
	if x1 <= x0 || y1 <= y0 {
		return
	}
	draw.Draw(img, image.Rect(x0, y0, x1, y1), &image.Uniform{col}, image.Point{}, draw.Src)
}

func blendRect(img *image.RGBA, x0, y0, x1, y1 int, col color.Color) {
	if x1 <= x0 || y1 <= y0 {
		return
	}
	draw.Draw(img, image.Rect(x0, y0, x1, y1), &image.Uniform{col}, image.Point{}, draw.Over)
}

func strokeRect(img *image.RGBA, x0, y0, x1, y1 int, col color.RGBA) {
	fillRect(img, x0, y0, x1, y0+1, col)
	fillRect(img, x0, y1-1, x1, y1, col)
	fillRect(img, x0, y0, x0+1, y1, col)
	fillRect(img, x1-1, y0, x1, y1, col)
}

func drawVLineDashed(img *image.RGBA, x, y0, y1 int, col color.RGBA) {
	for y := y0; y < y1; y += 8 {
		end := y + 4
		if end > y1 {
			end = y1
		}
		fillRect(img, x, y, x+1, end, col)
	}
}

func drawHLineDashed(img *image.RGBA, x0, x1, y int, col color.RGBA) {
	for x := x0; x < x1; x += 8 {
		end := x + 4
		if end > x1 {
			end = x1
		}
		fillRect(img, x, y, end, y+1, col)
	}
}

func drawAreaUnderPolyline(img *image.RGBA, pts []image.Point, baseY int, col color.Color) {
	if len(pts) < 2 {
		return
	}
	b := img.Bounds()
	r := vector.NewRasterizer(b.Dx(), b.Dy())
	r.MoveTo(float32(pts[0].X), float32(baseY))
	for _, p := range pts {
		r.LineTo(float32(p.X), float32(p.Y))
	}
	r.LineTo(float32(pts[len(pts)-1].X), float32(baseY))
	r.ClosePath()
	r.Draw(img, b, &image.Uniform{col}, image.Point{})
}

func drawPolylineAA(img *image.RGBA, pts []image.Point, width float32, col color.RGBA) {
	if len(pts) < 2 {
		return
	}
	b := img.Bounds()
	half := width / 2
	r := vector.NewRasterizer(b.Dx(), b.Dy())
	for i := 0; i < len(pts)-1; i++ {
		x0, y0 := float32(pts[i].X), float32(pts[i].Y)
		x1, y1 := float32(pts[i+1].X), float32(pts[i+1].Y)
		dx, dy := x1-x0, y1-y0
		length := float32(math.Hypot(float64(dx), float64(dy)))
		if length < 0.01 {
			continue
		}
		nx, ny := -dy/length*half, dx/length*half
		r.MoveTo(x0+nx, y0+ny)
		r.LineTo(x1+nx, y1+ny)
		r.LineTo(x1-nx, y1-ny)
		r.LineTo(x0-nx, y0-ny)
		r.ClosePath()
	}
	r.Draw(img, b, &image.Uniform{col}, image.Point{})
}

func drawFilledCircle(img *image.RGBA, cx, cy, radius int, col color.RGBA) {
	r2 := radius * radius
	for dy := -radius; dy <= radius; dy++ {
		for dx := -radius; dx <= radius; dx++ {
			if dx*dx+dy*dy <= r2 {
				x, y := cx+dx, cy+dy
				if image.Pt(x, y).In(img.Bounds()) {
					img.SetRGBA(x, y, col)
				}
			}
		}
	}
}

func measureText(face font.Face, s string) int {
	if face == nil {
		return len(s) * 8
	}
	d := &font.Drawer{Face: face}
	return d.MeasureString(s).Ceil()
}

func drawTextLeft(img *image.RGBA, face font.Face, s string, x, y int, col color.RGBA) {
	if face == nil || s == "" {
		return
	}
	d := &font.Drawer{
		Dst:  img,
		Src:  image.NewUniform(col),
		Face: face,
		Dot:  fixed.P(x, y),
	}
	d.DrawString(s)
}

func drawTextRight(img *image.RGBA, face font.Face, s string, x, y int, col color.RGBA) {
	w := measureText(face, s)
	drawTextLeft(img, face, s, x-w, y, col)
}

func drawTextCentered(img *image.RGBA, face font.Face, s string, cx, y int, col color.RGBA) {
	w := measureText(face, s)
	drawTextLeft(img, face, s, cx-w/2, y, col)
}

// SendWeComImage posts a PNG/JPG image directly to a WeCom group bot webhook (base64 + md5).
func SendWeComImage(ctx context.Context, webhookURL string, pngBytes []byte) error {
	if err := ValidateWeComWebhookURL(webhookURL); err != nil {
		return err
	}
	if len(pngBytes) == 0 {
		return fmt.Errorf("empty image payload")
	}
	if len(pngBytes) > wecomImageMaxBytes {
		return fmt.Errorf("全景图大小 %.2fMB 超过企微 2MB 限制", float64(len(pngBytes))/(1024*1024))
	}
	sum := md5.Sum(pngBytes)
	payload := map[string]any{
		"msgtype": "image",
		"image": map[string]string{
			"base64": base64.StdEncoding.EncodeToString(pngBytes),
			"md5":    hex.EncodeToString(sum[:]),
		},
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, webhookURL, bytes.NewReader(raw))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json; charset=utf-8")
	client := &http.Client{Timeout: 20 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("发送企微全景图失败: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("企微图片接口返回 HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	var wecomResp struct {
		ErrCode int    `json:"errcode"`
		ErrMsg  string `json:"errmsg"`
	}
	if json.Unmarshal(body, &wecomResp) == nil && wecomResp.ErrCode != 0 {
		return fmt.Errorf("企微图片接口返回错误 (%d): %s", wecomResp.ErrCode, wecomResp.ErrMsg)
	}
	return nil
}

// GetPanorama returns the paid-only 30-day panorama structured dataset.
func (s *AccountLifecycleService) GetPanorama(ctx context.Context, days int) (*AccountLifecyclePanoramaData, error) {
	if s == nil || s.repo == nil {
		return nil, fmt.Errorf("account lifecycle repository unavailable")
	}
	if days <= 0 || days > 90 {
		days = panoramaDefaultDays
	}
	return s.repo.GetPanoramaData(ctx, days)
}

// RenderPanoramaImage generates the live PNG image bytes for the paid-only panorama.
func (s *AccountLifecycleService) RenderPanoramaImage(ctx context.Context, days int) ([]byte, *AccountLifecyclePanoramaData, error) {
	data, err := s.GetPanorama(ctx, days)
	if err != nil {
		return nil, nil, err
	}
	pngBytes, err := RenderPanoramaPNG(data)
	if err != nil {
		return nil, data, err
	}
	return pngBytes, data, nil
}
