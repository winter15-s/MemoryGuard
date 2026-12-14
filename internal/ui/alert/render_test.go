package alert

import (
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"memory-tool/internal/monitor"
	"memory-tool/internal/sysmem"
	"memory-tool/internal/ui/gdiplus"
)

func TestDrawCardProducesHitRegionsAndValidImage(t *testing.T) {
	token, err := gdiplus.Startup()
	if err != nil {
		t.Fatalf("gdiplus.Startup failed: %v", err)
	}
	defer gdiplus.Shutdown(token)

	w := &Window{dpi: 96, alertFreeLimit: 15}
	pad, cardW, cardH := 20, 468, 274
	surf, err := gdiplus.NewSurface(cardW+pad*2, cardH+pad*2)
	if err != nil {
		t.Fatalf("NewSurface failed: %v", err)
	}
	defer surf.Close()

	const gb = uint64(1024 * 1024 * 1024)
	payload := monitor.AlertPayload{
		Stats: sysmem.MemoryStats{
			TotalBytes:     32 * gb,
			AvailableBytes: 32 * gb * 15 / 100,
			UsedBytes:      32 * gb * 85 / 100,
			UsedPercent:    85,
			FreePercent:    15,
		},
		TopApps: []sysmem.AppMemoryUsage{
			{Key: "blender", Name: "Blender", MemoryBytes: 25157770936},
			{Key: "chatgpt", Name: "ChatGPT", MemoryBytes: gb * 872 / 100},
			{Key: "python", Name: "Python", MemoryBytes: gb * 175 / 100},
			{Key: "chrome", Name: "Google Chrome", MemoryBytes: gb * 120 / 100},
		},
		Manual: false,
	}

	regions := w.drawCard(surf, cardW, cardH, pad, 1.0, payload, false, false, "", "", 15, nil, 0, 0, map[string]rowExitState{}, "", 0)
	if len(regions) < 5 {
		t.Fatalf("expected at least 5 hit regions (3 exit + toggle + clean + close), got %d", len(regions))
	}

	// 验证画布非空白，且如设置了预览导出环境变量则输出 PNG 供视觉复核
	nonZero := 0
	for i := 3; i < len(surf.Bits); i += 4 {
		if surf.Bits[i] > 0 {
			nonZero++
		}
	}
	if nonZero < cardW*cardH/2 {
		t.Fatalf("rendered card looks unexpectedly empty: nonZeroAlpha=%d", nonZero)
	}

	if outPath := os.Getenv("MEMORYGUARD_PREVIEW_PNG"); outPath != "" {
		img := image.NewRGBA(image.Rect(0, 0, surf.Width, surf.Height))
		// 铺一层柔和浅色模拟桌面壁纸衬底，方便直观检查毛玻璃阴影与圆角效果
		for y := 0; y < surf.Height; y++ {
			for x := 0; x < surf.Width; x++ {
				idx := (y*surf.Width + x) * 4
				sa := float64(surf.Bits[idx+3]) / 255.0
				// Premultiplied BGRA 合成到淡渐变背景上
				bgR := 220.0 + float64(x)/float64(surf.Width)*22.0
				bgG := 226.0 + float64(y)/float64(surf.Height)*16.0
				bgB := 235.0
				r := float64(surf.Bits[idx+2]) + bgR*(1-sa)
				g := float64(surf.Bits[idx+1]) + bgG*(1-sa)
				b := float64(surf.Bits[idx]) + bgB*(1-sa)
				img.SetRGBA(x, y, color.RGBA{
					R: clampU8(r),
					G: clampU8(g),
					B: clampU8(b),
					A: 255,
				})
			}
		}
		_ = os.MkdirAll(filepath.Dir(outPath), 0o755)
		f, err := os.Create(outPath)
		if err != nil {
			t.Fatalf("create preview png failed: %v", err)
		}
		defer f.Close()
		if err := png.Encode(f, img); err != nil {
			t.Fatalf("encode preview png failed: %v", err)
		}
	}
}

func clampU8(v float64) uint8 {
	if v < 0 {
		return 0
	}
	if v > 255 {
		return 255
	}
	return uint8(v)
}
