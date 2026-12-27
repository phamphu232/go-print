package main

import (
	"reflect"
	"strings"
	"testing"
)

func boolPtr(v bool) *bool { return &v }

func argsFor(t *testing.T, goos string, engine int, o printOptions) []string {
	t.Helper()
	_, args, err := buildPrintCommand(goos, "amd64", printRequest{PrinterID: "P", PrintEngine: engine, PrintOptions: o}, "a.pdf")
	if err != nil {
		t.Fatalf("%s engine %d %+v: %v", goos, engine, o, err)
	}
	return args
}

func TestSumatraOptions(t *testing.T) {
	o := printOptions{
		PageList: "1-3,5", PageSet: "odd", Copies: 2, Duplex: "long", Color: "monochrome",
		Noscale: true, Scale: "fit", Center: true, Paper: "76mm x 130mm", Tray: "2", DisableAutoRotation: true,
	}
	args := argsFor(t, "windows", engineSumatra, o)
	want := "1-3,5,odd,2x,duplexlong,monochrome,fit,center,paper=76mm x 130mm,bin=2,disable-auto-rotation"
	if got := args[len(args)-2]; got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
}

func TestCUPSOptions(t *testing.T) {
	o := printOptions{
		PageList: "1-3,5", PageSet: "even", Copies: 3, Collate: boolPtr(true), Duplex: "short", Color: "color",
		Noscale: true, Scale: "shrink", Paper: "76mm x 130mm", Tray: "Upper",
	}
	got := argsFor(t, "linux", engineCUPS, o)
	want := []string{"-d", "P", "-n", "3", "-o", "page-ranges=1-3,5", "-o", "page-set=even", "-o", "collate=true",
		"-o", "sides=two-sided-short-edge", "-o", "print-color-mode=color", "-o", "print-scaling=auto-fit",
		"-o", "media=Custom.76x130mm", "-o", "InputSlot=Upper", "--", "a.pdf"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q", got)
	}
}

func TestGhostscriptOptions(t *testing.T) {
	joined := strings.Join(argsFor(t, "windows", engineGhostscript, printOptions{PageList: "2-4", Copies: 2}), "|")
	if !strings.Contains(joined, "-dNumCopies=2|-sPageList=2-4") {
		t.Fatal(joined)
	}
}

func TestUnsupportedOptionsAreIgnored(t *testing.T) {
	sumatra := argsFor(t, "windows", engineSumatra, printOptions{Collate: boolPtr(true), DPI: 300})
	if want := []string{"-print-to", "P", "-silent", "a.pdf"}; !reflect.DeepEqual(sumatra, want) {
		t.Fatalf("sumatra: %q", sumatra)
	}

	cups := argsFor(t, "darwin", engineCUPS, printOptions{Center: true, DisableAutoRotation: true, Paper: "auto", KeepPageSize: true, Orientation: "landscape"})
	if want := []string{"-d", "P", "--", "a.pdf"}; !reflect.DeepEqual(cups, want) {
		t.Fatalf("cups: %q", cups)
	}

	gs := argsFor(t, "windows", engineGhostscript, printOptions{
		Collate: boolPtr(true), Duplex: "long", Color: "color", Scale: "fit", Center: true,
		Paper: "A4", Tray: "1", DisableAutoRotation: true, Noscale: true,
	})
	if plain := argsFor(t, "windows", engineGhostscript, printOptions{}); !reflect.DeepEqual(gs, plain) {
		t.Fatalf("ghostscript: %q", gs)
	}

	joined := strings.Join(argsFor(t, "windows", engineGhostscript, printOptions{PageList: "1", PageSet: "odd"}), "|")
	if !strings.Contains(joined, "|-sPageList=1|") {
		t.Fatal(joined)
	}
}

func TestInvalidOptions(t *testing.T) {
	cases := []struct {
		name   string
		goos   string
		engine int
		o      printOptions
	}{
		// Giá trị chứa dấu phẩy sẽ chèn thêm thiết lập của SumatraPDF
		{"paper injection", "windows", engineSumatra, printOptions{Paper: "A4,output=x"}},
		{"tray injection", "windows", engineSumatra, printOptions{Tray: "1,3x"}},
		{"page_list", "darwin", engineCUPS, printOptions{PageList: "1;2"}},
		{"page_set", "darwin", engineCUPS, printOptions{PageSet: "all"}},
		{"copies", "darwin", engineCUPS, printOptions{Copies: 1000}},
		{"duplex", "darwin", engineCUPS, printOptions{Duplex: "both"}},
		{"color", "darwin", engineCUPS, printOptions{Color: "red"}},
		{"scale", "darwin", engineCUPS, printOptions{Scale: "zoom"}},
		{"sumatra stretch", "windows", engineSumatra, printOptions{Scale: "stretch"}},
		{"cups stretch", "darwin", engineCUPS, printOptions{Scale: "stretch"}},
	}
	for _, c := range cases {
		req := printRequest{PrinterID: "P", PrintEngine: c.engine, PrintOptions: c.o}
		if _, _, err := buildPrintCommand(c.goos, "amd64", req, "a.pdf"); err == nil {
			t.Errorf("%s: expected an error", c.name)
		}
	}
}

func TestDPI(t *testing.T) {
	// Không gửi dpi thì giữ như trước: Ghostscript 300, CUPS theo mặc định của máy in
	if joined := strings.Join(argsFor(t, "windows", engineGhostscript, printOptions{}), "|"); !strings.Contains(joined, "|-r300|") {
		t.Fatal(joined)
	}
	if got := argsFor(t, "darwin", engineCUPS, printOptions{}); !reflect.DeepEqual(got, []string{"-d", "P", "--", "a.pdf"}) {
		t.Fatalf("got %q", got)
	}

	if joined := strings.Join(argsFor(t, "windows", engineGhostscript, printOptions{DPI: 600}), "|"); !strings.Contains(joined, "|-r600|") || strings.Contains(joined, "-r300") {
		t.Fatal(joined)
	}
	if got := argsFor(t, "linux", engineCUPS, printOptions{DPI: 203}); !reflect.DeepEqual(got, []string{"-d", "P", "-o", "printer-resolution=203dpi", "--", "a.pdf"}) {
		t.Fatalf("got %q", got)
	}

	for _, c := range []struct {
		goos   string
		engine int
		dpi    int
	}{{"darwin", engineCUPS, 10}, {"windows", engineGhostscript, 99999}} {
		req := printRequest{PrinterID: "P", PrintEngine: c.engine, PrintOptions: printOptions{DPI: c.dpi}}
		if _, _, err := buildPrintCommand(c.goos, "amd64", req, "a.pdf"); err == nil {
			t.Errorf("%s dpi %d: expected an error", c.goos, c.dpi)
		}
	}
}
