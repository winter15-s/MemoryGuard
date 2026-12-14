package gdiplus

import (
	"fmt"
	"math"
	"syscall"
	"unsafe"
)

var (
	modGdiplus = syscall.NewLazyDLL("gdiplus.dll")
	modGdi32   = syscall.NewLazyDLL("gdi32.dll")
	modUser32  = syscall.NewLazyDLL("user32.dll")

	procGdiplusStartup                   = modGdiplus.NewProc("GdiplusStartup")
	procGdiplusShutdown                  = modGdiplus.NewProc("GdiplusShutdown")
	procGdipCreateBitmapFromScan0        = modGdiplus.NewProc("GdipCreateBitmapFromScan0")
	procGdipGetImageGraphicsContext      = modGdiplus.NewProc("GdipGetImageGraphicsContext")
	procGdipDeleteGraphics               = modGdiplus.NewProc("GdipDeleteGraphics")
	procGdipDisposeImage                 = modGdiplus.NewProc("GdipDisposeImage")
	procGdipSetSmoothingMode             = modGdiplus.NewProc("GdipSetSmoothingMode")
	procGdipSetTextRenderingHint         = modGdiplus.NewProc("GdipSetTextRenderingHint")
	procGdipSetPixelOffsetMode           = modGdiplus.NewProc("GdipSetPixelOffsetMode")
	procGdipGraphicsClear                = modGdiplus.NewProc("GdipGraphicsClear")
	procGdipCreateSolidFill              = modGdiplus.NewProc("GdipCreateSolidFill")
	procGdipDeleteBrush                  = modGdiplus.NewProc("GdipDeleteBrush")
	procGdipCreatePen1                   = modGdiplus.NewProc("GdipCreatePen1")
	procGdipDeletePen                    = modGdiplus.NewProc("GdipDeletePen")
	procGdipCreatePath                   = modGdiplus.NewProc("GdipCreatePath")
	procGdipDeletePath                   = modGdiplus.NewProc("GdipDeletePath")
	procGdipAddPathArc                   = modGdiplus.NewProc("GdipAddPathArc")
	procGdipAddPathLine                  = modGdiplus.NewProc("GdipAddPathLine")
	procGdipClosePathFigure              = modGdiplus.NewProc("GdipClosePathFigure")
	procGdipFillPath                     = modGdiplus.NewProc("GdipFillPath")
	procGdipDrawPath                     = modGdiplus.NewProc("GdipDrawPath")
	procGdipFillEllipse                  = modGdiplus.NewProc("GdipFillEllipse")
	procGdipDrawEllipse                  = modGdiplus.NewProc("GdipDrawEllipse")
	procGdipSetClipPath                  = modGdiplus.NewProc("GdipSetClipPath")
	procGdipResetClip                    = modGdiplus.NewProc("GdipResetClip")
	procGdipDrawImageRectI               = modGdiplus.NewProc("GdipDrawImageRectI")
	procGdipCreateFontFamilyFromName     = modGdiplus.NewProc("GdipCreateFontFamilyFromName")
	procGdipDeleteFontFamily             = modGdiplus.NewProc("GdipDeleteFontFamily")
	procGdipCreateFont                   = modGdiplus.NewProc("GdipCreateFont")
	procGdipDeleteFont                   = modGdiplus.NewProc("GdipDeleteFont")
	procGdipCreateStringFormat           = modGdiplus.NewProc("GdipCreateStringFormat")
	procGdipDeleteStringFormat           = modGdiplus.NewProc("GdipDeleteStringFormat")
	procGdipSetStringFormatAlign         = modGdiplus.NewProc("GdipSetStringFormatAlign")
	procGdipSetStringFormatLineAlign     = modGdiplus.NewProc("GdipSetStringFormatLineAlign")
	procGdipSetStringFormatTrimming      = modGdiplus.NewProc("GdipSetStringFormatTrimming")
	procGdipSetStringFormatFlags         = modGdiplus.NewProc("GdipSetStringFormatFlags")
	procGdipDrawString                   = modGdiplus.NewProc("GdipDrawString")

	procCreateCompatibleDC = modGdi32.NewProc("CreateCompatibleDC")
	procDeleteDC           = modGdi32.NewProc("DeleteDC")
	procSelectObject       = modGdi32.NewProc("SelectObject")
	procDeleteObject       = modGdi32.NewProc("DeleteObject")
	procCreateDIBSection   = modGdi32.NewProc("CreateDIBSection")
	procBitBlt             = modGdi32.NewProc("BitBlt")

	procGetDC               = modUser32.NewProc("GetDC")
	procReleaseDC           = modUser32.NewProc("ReleaseDC")
	procUpdateLayeredWindow = modUser32.NewProc("UpdateLayeredWindow")
)

const (
	PixelFormat32bppPARGB = 0x000E200B

	SmoothingModeHighQuality        = 2
	TextRenderingHintAntiAliasGrid  = 3
	TextRenderingHintAntiAlias      = 4
	PixelOffsetModeHighQuality      = 2
	UnitPixel                       = 2

	FontStyleRegular = 0
	FontStyleBold    = 1

	StringAlignmentNear   = 0
	StringAlignmentCenter = 1
	StringAlignmentFar    = 2

	StringTrimmingEllipsisCharacter = 3
	StringFormatFlagsNoWrap         = 0x00001000

	CombineModeReplace = 0

	srccopy    = 0x00CC0020
	ulwAlpha   = 0x00000002
	acSrcOver  = 0x00
	acSrcAlpha = 0x01
)

type gdiplusStartupInput struct {
	GdiplusVersion           uint32
	DebugEventCallback       uintptr
	SuppressBackgroundThread int32
	SuppressExternalCodecs   int32
}

type bitmapInfoHeader struct {
	Size          uint32
	Width         int32
	Height        int32
	Planes        uint16
	BitCount      uint16
	Compression   uint32
	SizeImage     uint32
	XPelsPerMeter int32
	YPelsPerMeter int32
	ClrUsed       uint32
	ClrImportant  uint32
}

type bitmapInfo struct {
	Header bitmapInfoHeader
	Colors [1]uint32
}

type RectF struct {
	X, Y, W, H float32
}

type Point struct {
	X, Y int32
}

type Size struct {
	CX, CY int32
}

type blendFunction struct {
	BlendOp             byte
	BlendFlags          byte
	SourceConstantAlpha byte
	AlphaFormat         byte
}

// ARGB 将 0..255 的 A, R, G, B 打包为 GDI+ ARGB 颜色值。
func ARGB(a, r, g, b uint8) uint32 {
	return uint32(a)<<24 | uint32(r)<<16 | uint32(g)<<8 | uint32(b)
}

// Startup 初始化 GDI+ 运行时并返回 token。
func Startup() (uintptr, error) {
	var token uintptr
	input := gdiplusStartupInput{GdiplusVersion: 1}
	status, _, _ := procGdiplusStartup.Call(
		uintptr(unsafe.Pointer(&token)),
		uintptr(unsafe.Pointer(&input)),
		0,
	)
	if status != 0 {
		return 0, fmt.Errorf("GdiplusStartup 失败: status=%d", status)
	}
	return token, nil
}

// Shutdown 释放 GDI+ 运行时。
func Shutdown(token uintptr) {
	if token != 0 {
		_, _, _ = procGdiplusShutdown.Call(token)
	}
}

// Surface 封装基于 32-bit PARGB DIBSection 的高质量离屏绘制画布，可直接提交到 UpdateLayeredWindow。
type Surface struct {
	Width   int
	Height  int
	DC      uintptr
	Bitmap  uintptr
	OldBmp  uintptr
	Bits    []byte
	bitsPtr unsafe.Pointer
	gpBmp   uintptr
	G       uintptr
}

// NewSurface 创建指定尺寸的 32-bit Premultiplied ARGB 离屏绘制画布。
func NewSurface(w, h int) (*Surface, error) {
	if w <= 0 || h <= 0 {
		return nil, fmt.Errorf("无效画布尺寸: %dx%d", w, h)
	}
	screenDC, _, _ := procGetDC.Call(0)
	memDC, _, _ := procCreateCompatibleDC.Call(screenDC)
	_, _, _ = procReleaseDC.Call(0, screenDC)
	if memDC == 0 {
		return nil, fmt.Errorf("CreateCompatibleDC 失败")
	}

	var bi bitmapInfo
	bi.Header.Size = uint32(unsafe.Sizeof(bi.Header))
	bi.Header.Width = int32(w)
	bi.Header.Height = -int32(h) // top-down
	bi.Header.Planes = 1
	bi.Header.BitCount = 32

	var bitsPtr unsafe.Pointer
	hBmp, _, _ := procCreateDIBSection.Call(
		memDC,
		uintptr(unsafe.Pointer(&bi)),
		0,
		uintptr(unsafe.Pointer(&bitsPtr)),
		0,
		0,
	)
	if hBmp == 0 || bitsPtr == nil {
		_, _, _ = procDeleteDC.Call(memDC)
		return nil, fmt.Errorf("CreateDIBSection 失败")
	}
	oldBmp, _, _ := procSelectObject.Call(memDC, hBmp)

	var gpBmp uintptr
	st, _, _ := procGdipCreateBitmapFromScan0.Call(
		uintptr(w),
		uintptr(h),
		uintptr(w*4),
		PixelFormat32bppPARGB,
		uintptr(bitsPtr),
		uintptr(unsafe.Pointer(&gpBmp)),
	)
	if st != 0 || gpBmp == 0 {
		_, _, _ = procSelectObject.Call(memDC, oldBmp)
		_, _, _ = procDeleteObject.Call(hBmp)
		_, _, _ = procDeleteDC.Call(memDC)
		return nil, fmt.Errorf("GdipCreateBitmapFromScan0 失败: %d", st)
	}

	var gpG uintptr
	st, _, _ = procGdipGetImageGraphicsContext.Call(gpBmp, uintptr(unsafe.Pointer(&gpG)))
	if st != 0 || gpG == 0 {
		_, _, _ = procGdipDisposeImage.Call(gpBmp)
		_, _, _ = procSelectObject.Call(memDC, oldBmp)
		_, _, _ = procDeleteObject.Call(hBmp)
		_, _, _ = procDeleteDC.Call(memDC)
		return nil, fmt.Errorf("GdipGetImageGraphicsContext 失败: %d", st)
	}

	_, _, _ = procGdipSetSmoothingMode.Call(gpG, SmoothingModeHighQuality)
	_, _, _ = procGdipSetTextRenderingHint.Call(gpG, TextRenderingHintAntiAliasGrid)
	_, _, _ = procGdipSetPixelOffsetMode.Call(gpG, PixelOffsetModeHighQuality)

	return &Surface{
		Width:   w,
		Height:  h,
		DC:      memDC,
		Bitmap:  hBmp,
		OldBmp:  oldBmp,
		Bits:    unsafe.Slice((*byte)(bitsPtr), w*h*4),
		bitsPtr: bitsPtr,
		gpBmp:   gpBmp,
		G:       gpG,
	}, nil
}

// Close 释放画布占用的所有 GDI+ 与 Win32 GDI 资源。
func (s *Surface) Close() {
	if s == nil {
		return
	}
	if s.G != 0 {
		_, _, _ = procGdipDeleteGraphics.Call(s.G)
		s.G = 0
	}
	if s.gpBmp != 0 {
		_, _, _ = procGdipDisposeImage.Call(s.gpBmp)
		s.gpBmp = 0
	}
	if s.DC != 0 {
		if s.OldBmp != 0 {
			_, _, _ = procSelectObject.Call(s.DC, s.OldBmp)
			s.OldBmp = 0
		}
		if s.Bitmap != 0 {
			_, _, _ = procDeleteObject.Call(s.Bitmap)
			s.Bitmap = 0
		}
		_, _, _ = procDeleteDC.Call(s.DC)
		s.DC = 0
	}
}

// Clear 用指定 ARGB 颜色清空整张画布。
func (s *Surface) Clear(argb uint32) {
	_, _, _ = procGdipGraphicsClear.Call(s.G, uintptr(argb))
}

// CommitToLayeredWindow 将画布以每像素 Alpha 方式提交到分层窗口。
func (s *Surface) CommitToLayeredWindow(hwnd uintptr, x, y int32) error {
	screenDC, _, _ := procGetDC.Call(0)
	defer procReleaseDC.Call(0, screenDC)

	dst := Point{X: x, Y: y}
	sz := Size{CX: int32(s.Width), CY: int32(s.Height)}
	src := Point{X: 0, Y: 0}
	bf := blendFunction{
		BlendOp:             acSrcOver,
		BlendFlags:          0,
		SourceConstantAlpha: 255,
		AlphaFormat:         acSrcAlpha,
	}

	r1, _, err := procUpdateLayeredWindow.Call(
		hwnd,
		screenDC,
		uintptr(unsafe.Pointer(&dst)),
		uintptr(unsafe.Pointer(&sz)),
		s.DC,
		uintptr(unsafe.Pointer(&src)),
		0,
		uintptr(unsafe.Pointer(&bf)),
		ulwAlpha,
	)
	if r1 == 0 {
		return fmt.Errorf("UpdateLayeredWindow 失败: %w", err)
	}
	return nil
}

// RoundRectPath 构建抗锯齿圆角矩形路径。调用方需负责 DeletePath。
func RoundRectPath(x, y, w, h, radius float32) uintptr {
	var path uintptr
	_, _, _ = procGdipCreatePath.Call(0, uintptr(unsafe.Pointer(&path)))
	if path == 0 {
		return 0
	}
	d := radius * 2
	if d > w {
		d = w
	}
	if d > h {
		d = h
	}
	if d <= 0 {
		_, _, _ = procGdipAddPathLine.Call(path, f32(x), f32(y), f32(x+w), f32(y))
		_, _, _ = procGdipAddPathLine.Call(path, f32(x+w), f32(y), f32(x+w), f32(y+h))
		_, _, _ = procGdipAddPathLine.Call(path, f32(x+w), f32(y+h), f32(x), f32(y+h))
		_, _, _ = procGdipClosePathFigure.Call(path)
		return path
	}
	_, _, _ = procGdipAddPathArc.Call(path, f32(x), f32(y), f32(d), f32(d), f32(180), f32(90))
	_, _, _ = procGdipAddPathArc.Call(path, f32(x+w-d), f32(y), f32(d), f32(d), f32(270), f32(90))
	_, _, _ = procGdipAddPathArc.Call(path, f32(x+w-d), f32(y+h-d), f32(d), f32(d), f32(0), f32(90))
	_, _, _ = procGdipAddPathArc.Call(path, f32(x), f32(y+h-d), f32(d), f32(d), f32(90), f32(90))
	_, _, _ = procGdipClosePathFigure.Call(path)
	return path
}

func DeletePath(path uintptr) {
	if path != 0 {
		_, _, _ = procGdipDeletePath.Call(path)
	}
}

// FillRoundRect 填充圆角矩形。
func (s *Surface) FillRoundRect(x, y, w, h, radius float32, argb uint32) {
	path := RoundRectPath(x, y, w, h, radius)
	if path == 0 {
		return
	}
	defer DeletePath(path)

	var brush uintptr
	_, _, _ = procGdipCreateSolidFill.Call(uintptr(argb), uintptr(unsafe.Pointer(&brush)))
	if brush == 0 {
		return
	}
	defer procGdipDeleteBrush.Call(brush)
	_, _, _ = procGdipFillPath.Call(s.G, brush, path)
}

// DrawRoundRect 描边圆角矩形。
func (s *Surface) DrawRoundRect(x, y, w, h, radius, strokeWidth float32, argb uint32) {
	path := RoundRectPath(x, y, w, h, radius)
	if path == 0 {
		return
	}
	defer DeletePath(path)

	var pen uintptr
	_, _, _ = procGdipCreatePen1.Call(uintptr(argb), f32(strokeWidth), UnitPixel, uintptr(unsafe.Pointer(&pen)))
	if pen == 0 {
		return
	}
	defer procGdipDeletePen.Call(pen)
	_, _, _ = procGdipDrawPath.Call(s.G, pen, path)
}

// FillEllipse 填充圆形/椭圆。
func (s *Surface) FillEllipse(x, y, w, h float32, argb uint32) {
	var brush uintptr
	_, _, _ = procGdipCreateSolidFill.Call(uintptr(argb), uintptr(unsafe.Pointer(&brush)))
	if brush == 0 {
		return
	}
	defer procGdipDeleteBrush.Call(brush)
	_, _, _ = procGdipFillEllipse.Call(s.G, brush, f32(x), f32(y), f32(w), f32(h))
}

// DrawEllipse 描边圆形/椭圆。
func (s *Surface) DrawEllipse(x, y, w, h, strokeWidth float32, argb uint32) {
	var pen uintptr
	_, _, _ = procGdipCreatePen1.Call(uintptr(argb), f32(strokeWidth), UnitPixel, uintptr(unsafe.Pointer(&pen)))
	if pen == 0 {
		return
	}
	defer procGdipDeletePen.Call(pen)
	_, _, _ = procGdipDrawEllipse.Call(s.G, pen, f32(x), f32(y), f32(w), f32(h))
}

// DrawWarningTriangle 绘制抗锯齿圆角三角形感叹号图标（高度还原参考图红三角风格）。
func (s *Surface) DrawWarningTriangle(x, y, size float32, fillColor, glyphColor uint32) {
	// 通过三个圆弧近似绘制圆润的等边警告三角形
	var path uintptr
	_, _, _ = procGdipCreatePath.Call(0, uintptr(unsafe.Pointer(&path)))
	if path == 0 {
		return
	}
	defer DeletePath(path)

	// 顶部、右下、左下三个顶点，配合圆角折线
	cx := x + size/2
	topY := y + size*0.07
	botY := y + size*0.92
	leftX := x + size*0.06
	rightX := x + size*0.94

	r := size * 0.095
	// 顶角弧
	_, _, _ = procGdipAddPathArc.Call(path, f32(cx-r), f32(topY), f32(r*2), f32(r*2), f32(210), f32(120))
	// 右下角弧
	_, _, _ = procGdipAddPathArc.Call(path, f32(rightX-r*2), f32(botY-r*2), f32(r*2), f32(r*2), f32(330), f32(120))
	// 左下角弧
	_, _, _ = procGdipAddPathArc.Call(path, f32(leftX), f32(botY-r*2), f32(r*2), f32(r*2), f32(90), f32(120))
	_, _, _ = procGdipClosePathFigure.Call(path)

	var brush uintptr
	_, _, _ = procGdipCreateSolidFill.Call(uintptr(fillColor), uintptr(unsafe.Pointer(&brush)))
	if brush != 0 {
		_, _, _ = procGdipFillPath.Call(s.G, brush, path)
		_, _, _ = procGdipDeleteBrush.Call(brush)
	}

	// 感叹号竖杠（圆角胶囊）
	barW := size * 0.125
	barH := size * 0.34
	barX := cx - barW/2
	barY := y + size*0.32
	s.FillRoundRect(barX, barY, barW, barH, barW/2, glyphColor)

	// 感叹号圆点
	dotD := size * 0.135
	s.FillEllipse(cx-dotD/2, y+size*0.72, dotD, dotD, glyphColor)
}

// DrawCheckCircle 绘制抗锯齿圆形对勾图标（用于手动查看且内存充足时）。
func (s *Surface) DrawCheckCircle(x, y, size float32, fillColor, glyphColor uint32) {
	pad := size * 0.06
	d := size - pad*2
	s.FillEllipse(x+pad, y+pad, d, d, fillColor)

	var path uintptr
	_, _, _ = procGdipCreatePath.Call(0, uintptr(unsafe.Pointer(&path)))
	if path == 0 {
		return
	}
	defer DeletePath(path)

	x1, y1 := x+size*0.30, y+size*0.52
	x2, y2 := x+size*0.44, y+size*0.66
	x3, y3 := x+size*0.71, y+size*0.37
	_, _, _ = procGdipAddPathLine.Call(path, f32(x1), f32(y1), f32(x2), f32(y2))
	_, _, _ = procGdipAddPathLine.Call(path, f32(x2), f32(y2), f32(x3), f32(y3))

	var pen uintptr
	_, _, _ = procGdipCreatePen1.Call(uintptr(glyphColor), f32(size*0.10), UnitPixel, uintptr(unsafe.Pointer(&pen)))
	if pen != 0 {
		_, _, _ = procGdipDrawPath.Call(s.G, pen, path)
		_, _, _ = procGdipDeletePen.Call(pen)
	}
}

// DrawText 使用指定字体、大小、粗细、对齐与颜色绘制抗锯齿文本。
func (s *Surface) DrawText(
	text string,
	fontName string,
	fontSizePx float32,
	bold bool,
	color uint32,
	rect RectF,
	hAlign int32,
	vAlign int32,
	ellipsis bool,
) {
	if text == "" {
		return
	}
	u16Text, err := syscall.UTF16FromString(text)
	if err != nil {
		return
	}
	u16Font, err := syscall.UTF16PtrFromString(fontName)
	if err != nil {
		return
	}

	var family uintptr
	_, _, _ = procGdipCreateFontFamilyFromName.Call(
		uintptr(unsafe.Pointer(u16Font)),
		0,
		uintptr(unsafe.Pointer(&family)),
	)
	if family == 0 {
		fallback, _ := syscall.UTF16PtrFromString("Segoe UI")
		_, _, _ = procGdipCreateFontFamilyFromName.Call(
			uintptr(unsafe.Pointer(fallback)),
			0,
			uintptr(unsafe.Pointer(&family)),
		)
	}
	if family == 0 {
		return
	}
	defer procGdipDeleteFontFamily.Call(family)

	style := uintptr(FontStyleRegular)
	if bold {
		style = uintptr(FontStyleBold)
	}
	var font uintptr
	_, _, _ = procGdipCreateFont.Call(family, f32(fontSizePx), style, UnitPixel, uintptr(unsafe.Pointer(&font)))
	if font == 0 {
		return
	}
	defer procGdipDeleteFont.Call(font)

	var format uintptr
	_, _, _ = procGdipCreateStringFormat.Call(0, 0, uintptr(unsafe.Pointer(&format)))
	if format != 0 {
		defer procGdipDeleteStringFormat.Call(format)
		_, _, _ = procGdipSetStringFormatAlign.Call(format, uintptr(hAlign))
		_, _, _ = procGdipSetStringFormatLineAlign.Call(format, uintptr(vAlign))
		if ellipsis {
			_, _, _ = procGdipSetStringFormatTrimming.Call(format, StringTrimmingEllipsisCharacter)
			_, _, _ = procGdipSetStringFormatFlags.Call(format, StringFormatFlagsNoWrap)
		}
	}

	var brush uintptr
	_, _, _ = procGdipCreateSolidFill.Call(uintptr(color), uintptr(unsafe.Pointer(&brush)))
	if brush == 0 {
		return
	}
	defer procGdipDeleteBrush.Call(brush)

	textLen := len(u16Text) - 1 // 不含结尾 NUL
	_, _, _ = procGdipDrawString.Call(
		s.G,
		uintptr(unsafe.Pointer(&u16Text[0])),
		uintptr(textLen),
		font,
		uintptr(unsafe.Pointer(&rect)),
		format,
		brush,
	)
}

// DrawClippedFrostedBackdrop 将模糊后的毛玻璃像素缓冲区绘制到圆角卡片区域内。
func (s *Surface) DrawClippedFrostedBackdrop(x, y, w, h, radius float32, bgPixels []byte, bgW, bgH int) {
	if len(bgPixels) < bgW*bgH*4 || bgW <= 0 || bgH <= 0 {
		return
	}
	path := RoundRectPath(x, y, w, h, radius)
	if path == 0 {
		return
	}
	defer DeletePath(path)

	var gpImg uintptr
	st, _, _ := procGdipCreateBitmapFromScan0.Call(
		uintptr(bgW),
		uintptr(bgH),
		uintptr(bgW*4),
		PixelFormat32bppPARGB,
		uintptr(unsafe.Pointer(&bgPixels[0])),
		uintptr(unsafe.Pointer(&gpImg)),
	)
	if st != 0 || gpImg == 0 {
		return
	}
	defer procGdipDisposeImage.Call(gpImg)

	_, _, _ = procGdipSetClipPath.Call(s.G, path, CombineModeReplace)
	_, _, _ = procGdipDrawImageRectI.Call(s.G, gpImg, uintptr(int32(x)), uintptr(int32(y)), uintptr(int32(w)), uintptr(int32(h)))
	_, _, _ = procGdipResetClip.Call(s.G)
}

// CaptureBlurredBackdrop 截取屏幕指定矩形并应用高质量快速模糊 + 浅色磨砂蒙版，输出 32-bit PARGB 缓冲。
func CaptureBlurredBackdrop(screenX, screenY, w, h int, blurRadius int) []byte {
	if w <= 0 || h <= 0 {
		return nil
	}
	screenDC, _, _ := procGetDC.Call(0)
	if screenDC == 0 {
		return nil
	}
	defer procReleaseDC.Call(0, screenDC)

	memDC, _, _ := procCreateCompatibleDC.Call(screenDC)
	if memDC == 0 {
		return nil
	}
	defer procDeleteDC.Call(memDC)

	var bi bitmapInfo
	bi.Header.Size = uint32(unsafe.Sizeof(bi.Header))
	bi.Header.Width = int32(w)
	bi.Header.Height = -int32(h)
	bi.Header.Planes = 1
	bi.Header.BitCount = 32

	var bitsPtr unsafe.Pointer
	hBmp, _, _ := procCreateDIBSection.Call(
		memDC,
		uintptr(unsafe.Pointer(&bi)),
		0,
		uintptr(unsafe.Pointer(&bitsPtr)),
		0,
		0,
	)
	if hBmp == 0 || bitsPtr == nil {
		return nil
	}
	defer procDeleteObject.Call(hBmp)

	oldBmp, _, _ := procSelectObject.Call(memDC, hBmp)
	defer procSelectObject.Call(memDC, oldBmp)

	r1, _, _ := procBitBlt.Call(
		memDC,
		0, 0,
		uintptr(w), uintptr(h),
		screenDC,
		uintptr(screenX), uintptr(screenY),
		srccopy,
	)
	if r1 == 0 {
		return nil
	}

	raw := unsafe.Slice((*byte)(bitsPtr), w*h*4)
	out := make([]byte, len(raw))
	copy(out, raw)

	// 2 轮可分离 Box Blur（近似高斯模糊，兼顾速度与柔和度）
	if blurRadius > 0 {
		tmp := make([]byte, len(out))
		for pass := 0; pass < 2; pass++ {
			boxBlurH(out, tmp, w, h, blurRadius)
			boxBlurV(tmp, out, w, h, blurRadius)
		}
	}

	// 叠加浅灰白半透明磨砂玻璃层（参考图质感：约 76% 浅灰白 + 24% 模糊背景透色，整体不透明度 95%）
	const (
		tintR = 244.0
		tintG = 244.0
		tintB = 247.0
		tintW = 0.78
		bgW   = 1.0 - tintW
		alpha = 246 // 96% 不透明，柔和透气又保证极高可读性
	)
	aScale := float64(alpha) / 255.0
	for i := 0; i < len(out); i += 4 {
		b := float64(out[i])*bgW + tintB*tintW
		g := float64(out[i+1])*bgW + tintG*tintW
		r := float64(out[i+2])*bgW + tintR*tintW

		out[i] = clampByte(b * aScale)
		out[i+1] = clampByte(g * aScale)
		out[i+2] = clampByte(r * aScale)
		out[i+3] = alpha
	}
	return out
}

func boxBlurH(src, dst []byte, w, h, r int) {
	div := 2*r + 1
	for y := 0; y < h; y++ {
		row := y * w * 4
		var sumB, sumG, sumR int
		for ix := -r; ix <= r; ix++ {
			cx := ix
			if cx < 0 {
				cx = 0
			} else if cx >= w {
				cx = w - 1
			}
			idx := row + cx*4
			sumB += int(src[idx])
			sumG += int(src[idx+1])
			sumR += int(src[idx+2])
		}
		for x := 0; x < w; x++ {
			dIdx := row + x*4
			dst[dIdx] = byte(sumB / div)
			dst[dIdx+1] = byte(sumG / div)
			dst[dIdx+2] = byte(sumR / div)
			dst[dIdx+3] = 255

			removeX := x - r
			if removeX < 0 {
				removeX = 0
			}
			addX := x + r + 1
			if addX >= w {
				addX = w - 1
			}
			rIdx := row + removeX*4
			aIdx := row + addX*4
			sumB += int(src[aIdx]) - int(src[rIdx])
			sumG += int(src[aIdx+1]) - int(src[rIdx+1])
			sumR += int(src[aIdx+2]) - int(src[rIdx+2])
		}
	}
}

func boxBlurV(src, dst []byte, w, h, r int) {
	div := 2*r + 1
	stride := w * 4
	for x := 0; x < w; x++ {
		col := x * 4
		var sumB, sumG, sumR int
		for iy := -r; iy <= r; iy++ {
			cy := iy
			if cy < 0 {
				cy = 0
			} else if cy >= h {
				cy = h - 1
			}
			idx := cy*stride + col
			sumB += int(src[idx])
			sumG += int(src[idx+1])
			sumR += int(src[idx+2])
		}
		for y := 0; y < h; y++ {
			dIdx := y*stride + col
			dst[dIdx] = byte(sumB / div)
			dst[dIdx+1] = byte(sumG / div)
			dst[dIdx+2] = byte(sumR / div)
			dst[dIdx+3] = 255

			removeY := y - r
			if removeY < 0 {
				removeY = 0
			}
			addY := y + r + 1
			if addY >= h {
				addY = h - 1
			}
			rIdx := removeY*stride + col
			aIdx := addY*stride + col
			sumB += int(src[aIdx]) - int(src[rIdx])
			sumG += int(src[aIdx+1]) - int(src[rIdx+1])
			sumR += int(src[aIdx+2]) - int(src[rIdx+2])
		}
	}
}

func clampByte(v float64) byte {
	if v < 0 {
		return 0
	}
	if v > 255 {
		return 255
	}
	return byte(v)
}

func f32(v float32) uintptr {
	return uintptr(math.Float32bits(v))
}
