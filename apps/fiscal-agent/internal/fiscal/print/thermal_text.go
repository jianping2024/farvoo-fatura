package print

import (
	"bytes"
	"log"

	"farvoo-fiscal-agent/internal/escposbitmap"
	"farvoo-fiscal-agent/internal/escposenc"
)

// thermalEncoding follows Agent config text_encoding (auto|han_firmware|utf8|latin).
// ONLY SetThermalEncoding mutates this.
var thermalEncoding = "auto"

// hanBitmapFontPx follows Agent config han_bitmap_font_px (clamped 16..40, default 22).
// ONLY SetHanBitmapFontPx mutates this.
var hanBitmapFontPx = escposbitmap.DefaultFontPx

// SetThermalEncoding is the ONLY writer for FT thermal text_encoding policy.
func SetThermalEncoding(raw string) {
	thermalEncoding = escposenc.NormalizeThermalEncoding(raw)
}

// SetHanBitmapFontPx is the ONLY writer for FT thermal Han bitmap base px.
func SetHanBitmapFontPx(px int) {
	if px <= 0 {
		hanBitmapFontPx = escposbitmap.DefaultFontPx
		return
	}
	hanBitmapFontPx = escposbitmap.ClampFontPx(px)
}

type thermalLineStyle struct {
	Bold bool
	// DoubleW / DoubleH mirror the caller's GS ! size so Han lines (bitmap or firmware) match.
	DoubleW bool
	DoubleH bool
	// BaseFontPx overrides hanBitmapFontPx for this render call when > 0.
	BaseFontPx int
}

// emitThermalLine is the ONLY FT receipt text emitter (docs/fiscal-thermal-text-encoding.zh.md).
// Bitmap lines must not append LF (GS v 0 already advances paper).
func emitThermalLine(b *bytes.Buffer, s string, sty thermalLineStyle) {
	switch thermalEncoding {
	case "utf8":
		b.WriteString(s)
		b.WriteByte('\n')
	case "latin":
		b.Write(escposenc.Windows1252(s))
		b.WriteByte('\n')
	case "han_firmware": // opt-in: printer Han font when the code page probe passes B
		switch escposenc.LinePathFor(s) {
		case escposenc.PathHanFirmware:
			b.Write(escposenc.HanFirmwareLine(s, escposenc.FontASize(sty.DoubleW, sty.DoubleH)))
			b.WriteByte('\n')
		case escposenc.PathRaster:
			emitThermalRaster(b, s, sty)
		default:
			b.Write(escposenc.Windows1252(s))
			b.WriteByte('\n')
		}
	default: // auto — every line beyond WPC1252 → GS v 0 (printer-agnostic)
		if escposenc.NeedsRaster(s) {
			emitThermalRaster(b, s, sty)
			return
		}
		b.Write(escposenc.Windows1252(s))
		b.WriteByte('\n')
	}
}

// emitThermalRaster — escposbitmap.Line at the caller's size; on render failure prints the
// line in Font A with '?' placeholders (never dropped).
func emitThermalRaster(b *bytes.Buffer, s string, sty thermalLineStyle) {
	basePx := hanBitmapFontPx
	if sty.BaseFontPx > 0 {
		basePx = escposbitmap.ClampFontPx(sty.BaseFontPx)
	}
	raster := escposbitmap.Line(s, escposbitmap.Style{
		Bold:    sty.Bold,
		DoubleW: sty.DoubleW,
		DoubleH: sty.DoubleH,
	}, basePx)
	if len(raster) > 0 {
		b.Write(raster)
		return
	}
	log.Printf("thermal bitmap render failed; printing Font A fallback: %q", s)
	b.Write(escposenc.Windows1252Placeholder(s))
	b.WriteByte('\n')
}
