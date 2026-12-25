package print

import (
	"encoding/json"
	"fmt"
	"strings"
	"unicode/utf8"

	"farvoo-fiscal-agent/internal/escposbitmap"
)

const (
	TemplateSchemaVersion = 1
	ScopeReceipt80mm      = "receipt_80mm"

	TemplateTopGapMin  = 0
	TemplateTopGapMax  = 40
	TemplateCutFeedMin = 20
	TemplateCutFeedMax = 60
	TemplateBlockGapMax = 40
	TemplateCustomTextMaxRunes = 200
)

// TemplateConfig defines the customizable visual layout for an 80mm fiscal receipt.
// Authority: docs/fiscal-print-template-editor.zh.md
type TemplateConfig struct {
	SchemaVersion   int             `json:"schema_version"`
	PaperWidthCols  int             `json:"paper_width_cols"`
	TopGapDots      int             `json:"top_gap_dots"`
	CutFeedDots     int             `json:"cut_feed_dots"`
	HanBitmapFontPx int             `json:"han_bitmap_font_px,omitempty"`
	Blocks          []TemplateBlock `json:"blocks"`
}

// TemplateBlock configures one ordered block on the 80mm receipt.
type TemplateBlock struct {
	ID            string `json:"id"`
	Visible       bool   `json:"visible"`
	Align         string `json:"align"`
	Bold          bool   `json:"bold"`
	SizeMode      string `json:"size_mode"`
	GapBeforeDots int    `json:"gap_before_dots,omitempty"`
	CustomText    string `json:"custom_text,omitempty"`
}

// TemplateBlockMeta describes UI metadata and compliance locks for a block ID.
type TemplateBlockMeta struct {
	ID           string   `json:"id"`
	Label        string   `json:"label"`
	Locked       bool     `json:"locked"`
	HasText      bool     `json:"has_text"`
	AllowedSizes []string `json:"allowed_sizes"`
}

// TemplatePreset is a built-in starting template offered by the editor.
type TemplatePreset struct {
	ID       string         `json:"id"`
	Name     string         `json:"name"`
	Template TemplateConfig `json:"template"`
}

// Block catalog (single source of truth for validation and editor metadata).
var blockCatalog = []TemplateBlockMeta{
	{ID: "merchant_legal_name", Label: "商户法定名称", Locked: true, AllowedSizes: []string{"1x1", "1x2", "2x2"}},
	{ID: "merchant_business_name", Label: "商户营业名", Locked: false, AllowedSizes: []string{"1x1", "1x2", "2x2"}},
	{ID: "merchant_address", Label: "商户地址", Locked: true, AllowedSizes: []string{"1x1", "1x2"}},
	{ID: "merchant_nif", Label: "商户 NIF", Locked: true, AllowedSizes: []string{"1x1", "1x2"}},
	{ID: "custom_header", Label: "自定义页头文字", Locked: false, HasText: true, AllowedSizes: []string{"1x1", "1x2", "2x2"}},
	{ID: "doc_identity", Label: "票号 / 日期 / 联次", Locked: true, AllowedSizes: []string{"1x1"}},
	{ID: "mesa", Label: "桌号 (MESA)", Locked: false, AllowedSizes: []string{"1x1", "1x2", "2x2"}},
	{ID: "customer", Label: "客户信息", Locked: true, AllowedSizes: []string{"1x1"}},
	{ID: "items_table", Label: "明细表（含表头）", Locked: true, AllowedSizes: []string{"1x1"}},
	{ID: "totals_subtotal_tax", Label: "不含税合计 / 税额", Locked: true, AllowedSizes: []string{"1x1"}},
	{ID: "totals_grand", Label: "应付总额 TOTAL", Locked: true, AllowedSizes: []string{"1x1", "1x2", "2x2"}},
	{ID: "payments", Label: "付款与找零", Locked: true, AllowedSizes: []string{"1x1"}},
	{ID: "iva_summary", Label: "Resumo IVA 税率表", Locked: true, AllowedSizes: []string{"1x1"}},
	{ID: "custom_footer", Label: "自定义页脚文字", Locked: false, HasText: true, AllowedSizes: []string{"1x1", "1x2", "2x2"}},
	{ID: "certification_line", Label: "认证句（含 4 字哈希）", Locked: true, AllowedSizes: []string{"1x1"}},
	{ID: "atcud", Label: "ATCUD 编码", Locked: true, AllowedSizes: []string{"1x1"}},
	{ID: "qr_code", Label: "合规二维码 (QR)", Locked: true, AllowedSizes: []string{"1x1"}},
}

var blockMetaMap = func() map[string]TemplateBlockMeta {
	m := make(map[string]TemplateBlockMeta, len(blockCatalog))
	for _, meta := range blockCatalog {
		m[meta.ID] = meta
	}
	return m
}()

// TemplateBlockCatalog returns a copy of the block metadata list for UI rendering.
func TemplateBlockCatalog() []TemplateBlockMeta {
	out := make([]TemplateBlockMeta, len(blockCatalog))
	for i, m := range blockCatalog {
		sizes := make([]string, len(m.AllowedSizes))
		copy(sizes, m.AllowedSizes)
		m.AllowedSizes = sizes
		out[i] = m
	}
	return out
}

// DefaultTemplate returns the built-in standard template matching fiscal-ft-receipt-layout.zh.md byte-for-byte.
func DefaultTemplate() TemplateConfig {
	return TemplateConfig{
		SchemaVersion:  TemplateSchemaVersion,
		PaperWidthCols: receiptWidth,
		TopGapDots:     int(receiptTopGapDots),
		CutFeedDots:    int(cutFeedDots),
		Blocks: []TemplateBlock{
			{ID: "merchant_legal_name", Visible: true, Align: "center", Bold: true, SizeMode: "1x2"},
			{ID: "merchant_business_name", Visible: true, Align: "center", Bold: false, SizeMode: "1x1"},
			{ID: "merchant_address", Visible: true, Align: "center", Bold: false, SizeMode: "1x1"},
			{ID: "merchant_nif", Visible: true, Align: "center", Bold: false, SizeMode: "1x1"},
			{ID: "custom_header", Visible: false, Align: "center", Bold: false, SizeMode: "1x1"},
			{ID: "doc_identity", Visible: true, Align: "left", Bold: true, SizeMode: "1x1"},
			{ID: "mesa", Visible: true, Align: "left", Bold: false, SizeMode: "1x1"},
			{ID: "customer", Visible: true, Align: "left", Bold: false, SizeMode: "1x1"},
			{ID: "items_table", Visible: true, Align: "left", Bold: false, SizeMode: "1x1"},
			{ID: "totals_subtotal_tax", Visible: true, Align: "left", Bold: false, SizeMode: "1x1"},
			{ID: "totals_grand", Visible: true, Align: "left", Bold: true, SizeMode: "1x2"},
			{ID: "payments", Visible: true, Align: "left", Bold: false, SizeMode: "1x1"},
			{ID: "iva_summary", Visible: true, Align: "left", Bold: false, SizeMode: "1x1"},
			{ID: "custom_footer", Visible: false, Align: "center", Bold: false, SizeMode: "1x1"},
			{ID: "certification_line", Visible: true, Align: "center", Bold: false, SizeMode: "1x1"},
			{ID: "atcud", Visible: true, Align: "center", Bold: false, SizeMode: "1x1"},
			{ID: "qr_code", Visible: true, Align: "center", Bold: false, SizeMode: "1x1"},
		},
	}
}

// BuiltInPresets returns the 3 official preset templates.
func BuiltInPresets() []TemplatePreset {
	std := DefaultTemplate()

	compact := cloneTemplate(std)
	compact.TopGapDots = 2
	compact.CutFeedDots = 20
	setBlock(&compact, "merchant_legal_name", func(b *TemplateBlock) { b.SizeMode = "1x1" })
	setBlock(&compact, "merchant_business_name", func(b *TemplateBlock) { b.Visible = false })
	setBlock(&compact, "mesa", func(b *TemplateBlock) { b.Visible = false })
	setBlock(&compact, "totals_grand", func(b *TemplateBlock) { b.SizeMode = "1x1" })

	large := cloneTemplate(std)
	large.TopGapDots = 10
	large.CutFeedDots = 28
	setBlock(&large, "merchant_legal_name", func(b *TemplateBlock) { b.SizeMode = "2x2" })
	setBlock(&large, "mesa", func(b *TemplateBlock) { b.Align = "center"; b.Bold = true; b.SizeMode = "1x2"; b.GapBeforeDots = 6 })
	setBlock(&large, "totals_grand", func(b *TemplateBlock) { b.Align = "center"; b.SizeMode = "2x2"; b.GapBeforeDots = 6 })

	return []TemplatePreset{
		{ID: "standard", Name: "标准版", Template: std},
		{ID: "compact", Name: "紧凑省纸版", Template: compact},
		{ID: "large_total", Name: "大字总计版", Template: large},
	}
}

func cloneTemplate(src TemplateConfig) TemplateConfig {
	out := src
	out.Blocks = make([]TemplateBlock, len(src.Blocks))
	copy(out.Blocks, src.Blocks)
	return out
}

func setBlock(tpl *TemplateConfig, id string, fn func(*TemplateBlock)) {
	for i := range tpl.Blocks {
		if tpl.Blocks[i].ID == id {
			fn(&tpl.Blocks[i])
			return
		}
	}
}

// ParseTemplateJSON unmarshals and validates a template JSON string.
func ParseTemplateJSON(raw string) (*TemplateConfig, error) {
	var cfg TemplateConfig
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		return nil, fmt.Errorf("template json invalid: %w", err)
	}
	if err := ValidateTemplate(cfg); err != nil {
		return nil, err
	}
	return &cfg, nil
}

// forbiddenCustomKeywords blocks misleading fiscal wording in user-entered header/footer text.
var forbiddenCustomKeywords = []string{
	"atcud",
	"processado por",
	"procesado por",
	"programa certificado",
	"não serve de fatura",
	"nao serve de fatura",
	"fatura no",
	"invoice no",
	"nif:",
}

// ValidateTemplate enforces schema integrity and Portugal fiscal layout hard gates.
func ValidateTemplate(cfg TemplateConfig) error {
	if cfg.SchemaVersion != TemplateSchemaVersion {
		return fmt.Errorf("schema_version must be %d", TemplateSchemaVersion)
	}
	if cfg.PaperWidthCols != receiptWidth {
		return fmt.Errorf("paper_width_cols must be %d", receiptWidth)
	}
	if cfg.TopGapDots < TemplateTopGapMin || cfg.TopGapDots > TemplateTopGapMax {
		return fmt.Errorf("top_gap_dots must be between %d and %d", TemplateTopGapMin, TemplateTopGapMax)
	}
	if cfg.CutFeedDots < TemplateCutFeedMin || cfg.CutFeedDots > TemplateCutFeedMax {
		return fmt.Errorf("cut_feed_dots must be between %d and %d", TemplateCutFeedMin, TemplateCutFeedMax)
	}
	if cfg.HanBitmapFontPx != 0 && (cfg.HanBitmapFontPx < escposbitmap.MinFontPx || cfg.HanBitmapFontPx > escposbitmap.MaxFontPx) {
		return fmt.Errorf("han_bitmap_font_px must be 0 or between %d and %d", escposbitmap.MinFontPx, escposbitmap.MaxFontPx)
	}

	seen := make(map[string]int, len(cfg.Blocks))
	for i, b := range cfg.Blocks {
		meta, ok := blockMetaMap[b.ID]
		if !ok {
			return fmt.Errorf("unknown block id: %q", b.ID)
		}
		if _, dup := seen[b.ID]; dup {
			return fmt.Errorf("duplicate block id: %q", b.ID)
		}
		seen[b.ID] = i

		if meta.Locked && !b.Visible {
			return fmt.Errorf("locked block %q cannot be hidden", b.ID)
		}
		if b.Align != "left" && b.Align != "center" && b.Align != "right" {
			return fmt.Errorf("block %q has invalid align: %q", b.ID, b.Align)
		}
		if !sizeAllowed(meta.AllowedSizes, b.SizeMode) {
			return fmt.Errorf("block %q does not allow size_mode %q", b.ID, b.SizeMode)
		}
		if b.GapBeforeDots < 0 || b.GapBeforeDots > TemplateBlockGapMax {
			return fmt.Errorf("block %q gap_before_dots must be between 0 and %d", b.ID, TemplateBlockGapMax)
		}
		if !meta.HasText && strings.TrimSpace(b.CustomText) != "" {
			return fmt.Errorf("block %q does not accept custom_text", b.ID)
		}
		if meta.HasText {
			txt := strings.TrimSpace(b.CustomText)
			if utf8.RuneCountInString(txt) > TemplateCustomTextMaxRunes {
				return fmt.Errorf("block %q custom_text exceeds %d characters", b.ID, TemplateCustomTextMaxRunes)
			}
			low := strings.ToLower(txt)
			for _, kw := range forbiddenCustomKeywords {
				if strings.Contains(low, kw) {
					return fmt.Errorf("block %q custom_text contains forbidden fiscal term %q", b.ID, kw)
				}
			}
		}
	}

	for _, meta := range blockCatalog {
		if meta.Locked {
			if _, ok := seen[meta.ID]; !ok {
				return fmt.Errorf("missing required locked block %q", meta.ID)
			}
		}
	}

	qrIdx := seen["qr_code"]
	if certIdx, ok := seen["certification_line"]; ok && certIdx > qrIdx {
		return fmt.Errorf("certification_line must appear before qr_code")
	}
	if atcudIdx, ok := seen["atcud"]; ok && atcudIdx > qrIdx {
		return fmt.Errorf("atcud must appear before qr_code")
	}
	for i := qrIdx + 1; i < len(cfg.Blocks); i++ {
		if cfg.Blocks[i].Visible {
			return fmt.Errorf("visible block %q cannot appear after qr_code", cfg.Blocks[i].ID)
		}
	}
	return nil
}

func sizeAllowed(allowed []string, got string) bool {
	for _, s := range allowed {
		if s == got {
			return true
		}
	}
	return false
}
