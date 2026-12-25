package main

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

const (
	maxCopies = 100
	minDPI    = 72
	maxDPI    = 2400
	// Used by Ghostscript when the request has no dpi.
	defaultGhostscriptDPI = 300
)

// printOptions is the print_options object of /print. An option that the
// chosen engine cannot honour is rejected instead of being silently ignored;
// noscale, keep_page_size and orientation are exceptions, kept as hints.
type printOptions struct {
	KeepPageSize bool   `json:"keep_page_size"` // Ghostscript
	Orientation  string `json:"orientation"`    // Ghostscript
	Noscale      bool   `json:"noscale"`        // SumatraPDF, CUPS

	PageList            string `json:"page_list"` // "1-3,5"
	DPI                 int    `json:"dpi"`       // Ghostscript (default 300), CUPS
	PageSet             string `json:"page_set"`  // odd, even
	Copies              int    `json:"copies"`
	Collate             *bool  `json:"collate"`               // CUPS
	Duplex              string `json:"duplex"`                // none, long, short: SumatraPDF, CUPS
	Color               string `json:"color"`                 // color, monochrome: SumatraPDF, CUPS
	Scale               string `json:"scale"`                 // shrink, fit: SumatraPDF, CUPS; overrides noscale
	Center              bool   `json:"center"`                // SumatraPDF
	Paper               string `json:"paper"`                 // "A4", "76mm x 130mm": SumatraPDF, CUPS
	Tray                string `json:"tray"`                  // SumatraPDF, CUPS
	DisableAutoRotation bool   `json:"disable_auto_rotation"` // SumatraPDF
}

var (
	pagesPattern = regexp.MustCompile(`^\d+(-\d+)?(,\d+(-\d+)?)*$`)
	// No comma or "=", which would add further SumatraPDF settings.
	namePattern        = regexp.MustCompile(`^[A-Za-z0-9 ._()-]{1,60}$`)
	customPaperPattern = regexp.MustCompile(`^(\d+(?:\.\d+)?)mm x (\d+(?:\.\d+)?)mm$`)
)

var (
	sumatraDuplex = map[string]string{"none": "simplex", "long": "duplexlong", "short": "duplexshort"}
	cupsDuplex    = map[string]string{"none": "one-sided", "long": "two-sided-long-edge", "short": "two-sided-short-edge"}
	cupsScale     = map[string]string{"shrink": "auto-fit", "fit": "fit"}
)

// check validates the values, independently of the engine.
func (o printOptions) check() error {
	valid := func(value string, allowed ...string) bool {
		return value == "" || containsString(allowed, value)
	}

	switch {
	case o.PageList != "" && !pagesPattern.MatchString(o.PageList):
		return fmt.Errorf("page_list must look like 1-3,5")
	case o.DPI != 0 && (o.DPI < minDPI || o.DPI > maxDPI):
		return fmt.Errorf("dpi must be between %d and %d", minDPI, maxDPI)
	case !valid(o.PageSet, "odd", "even"):
		return fmt.Errorf("page_set must be odd or even")
	case o.Copies < 0 || o.Copies > maxCopies:
		return fmt.Errorf("copies must be between 1 and %d", maxCopies)
	case !valid(o.Duplex, "none", "long", "short"):
		return fmt.Errorf("duplex must be none, long or short")
	case !valid(o.Color, "color", "monochrome"):
		return fmt.Errorf("color must be color or monochrome")
	case !valid(o.Scale, "shrink", "fit"):
		return fmt.Errorf("scale must be shrink or fit")
	case o.Paper != "" && !namePattern.MatchString(o.Paper):
		return fmt.Errorf("paper contains unsupported characters")
	case o.Tray != "" && !namePattern.MatchString(o.Tray):
		return fmt.Errorf("tray contains unsupported characters")
	}

	return nil
}

func unsupported(engine string, options map[string]bool) error {
	for name, used := range options {
		if used {
			return fmt.Errorf("%s is not supported by %s", name, engine)
		}
	}
	return nil
}

// sumatraSettings returns the value of -print-settings, "" if none is needed.
func (o printOptions) sumatraSettings() (string, error) {
	// The bundled SumatraPDF 3.6 has no collate or dpi keyword.
	if err := unsupported("SumatraPDF", map[string]bool{"collate": o.Collate != nil, "dpi": o.DPI != 0}); err != nil {
		return "", err
	}

	var settings []string
	add := func(use bool, value string) {
		if use {
			settings = append(settings, value)
		}
	}

	add(o.PageList != "", o.PageList)
	add(o.PageSet != "", o.PageSet)
	add(o.Copies > 1, strconv.Itoa(o.Copies)+"x")
	add(o.Duplex != "", sumatraDuplex[o.Duplex])
	add(o.Color != "", o.Color)
	add(o.Scale != "", o.Scale)
	add(o.Scale == "" && o.Noscale, "noscale")
	add(o.Center, "center")
	add(o.Paper != "", "paper="+o.Paper)
	add(o.Tray != "", "bin="+o.Tray)
	add(o.DisableAutoRotation, "disable-auto-rotation")

	return strings.Join(settings, ","), nil
}

// cupsArgs returns the lp options.
func (o printOptions) cupsArgs() ([]string, error) {
	if err := unsupported("CUPS", map[string]bool{
		"center":                o.Center,
		"disable_auto_rotation": o.DisableAutoRotation,
		"paper auto":            o.Paper == "auto",
	}); err != nil {
		return nil, err
	}

	var args []string
	add := func(use bool, value string) {
		if use {
			args = append(args, "-o", value)
		}
	}

	if o.Copies > 1 {
		args = append(args, "-n", strconv.Itoa(o.Copies))
	}
	add(o.PageList != "", "page-ranges="+o.PageList)
	add(o.PageSet != "", "page-set="+o.PageSet)
	if o.Collate != nil {
		add(true, "collate="+strconv.FormatBool(*o.Collate))
	}
	add(o.Duplex != "", "sides="+cupsDuplex[o.Duplex])
	add(o.Color != "", "print-color-mode="+o.Color)
	add(o.Scale != "", "print-scaling="+cupsScale[o.Scale])
	add(o.Scale == "" && o.Noscale, "print-scaling=none")
	media := o.Paper
	if size := customPaperPattern.FindStringSubmatch(o.Paper); size != nil {
		media = "Custom." + size[1] + "x" + size[2] + "mm"
	}
	add(media != "", "media="+media)
	add(o.Tray != "", "InputSlot="+o.Tray)
	add(o.DPI != 0, "printer-resolution="+strconv.Itoa(o.DPI)+"dpi")

	return args, nil
}

// ghostscriptDPI is the resolution passed to -r.
func (o printOptions) ghostscriptDPI() int {
	if o.DPI == 0 {
		return defaultGhostscriptDPI
	}
	return o.DPI
}

// ghostscriptArgs returns the extra switches for the mswinpr2 device.
func (o printOptions) ghostscriptArgs() ([]string, error) {
	if err := unsupported("Ghostscript", map[string]bool{
		"collate":                 o.Collate != nil,
		"duplex":                  o.Duplex != "",
		"color":                   o.Color != "",
		"scale":                   o.Scale != "",
		"center":                  o.Center,
		"paper":                   o.Paper != "",
		"tray":                    o.Tray != "",
		"disable_auto_rotation":   o.DisableAutoRotation,
		"page_list with page_set": o.PageList != "" && o.PageSet != "",
	}); err != nil {
		return nil, err
	}

	var args []string
	if o.Copies > 1 {
		args = append(args, "-dNumCopies="+strconv.Itoa(o.Copies))
	}
	if list := o.PageList + o.PageSet; list != "" {
		args = append(args, "-sPageList="+list)
	}

	return args, nil
}
