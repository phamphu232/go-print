package main

import (
	"bytes"
	"fmt"
	"net/http"
	"runtime"
	"strings"
	"time"
)

// A built-in page to try printing from a browser: pick a printer, set the
// options and press Print. It prints a small built-in sample page, served by
// testPrintSample, so no file or URL has to be provided. The page calls the
// regular /print endpoint, so it exercises exactly what a real client does.

func testPrintPage(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/test-print/" {
		http.NotFound(w, r)
		return
	}

	page := strings.NewReplacer(
		"__OS__", runtime.GOOS,
		"__PROCESSOR__", getSetting().PrintProcessor,
	).Replace(testPrintHTML)

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	fmt.Fprint(w, page)
}

// testPrintSample serves a one-page PDF built on the fly. It needs no login:
// /print's downloader cannot send one, and the content is harmless.
func testPrintSample(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/pdf")
	w.Write(samplePDF(time.Now().Format("2006-01-02 15:04:05")))
}

// samplePDF builds a minimal single-page A4 PDF (Helvetica text) by hand,
// computing the xref offsets as it goes.
func samplePDF(stamp string) []byte {
	text := fmt.Sprintf("BT /F1 28 Tf 72 740 Td (Go Print - test page) Tj "+
		"/F1 14 Tf 0 -40 Td (If you can read this, printing works.) Tj "+
		"0 -24 Td (%s) Tj ET", stamp)

	objs := []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 595 842] /Contents 4 0 R /Resources << /Font << /F1 5 0 R >> >> >>",
		fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(text), text),
		"<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>",
	}

	var buf bytes.Buffer
	buf.WriteString("%PDF-1.4\n")

	offsets := make([]int, len(objs))
	for i, o := range objs {
		offsets[i] = buf.Len()
		fmt.Fprintf(&buf, "%d 0 obj\n%s\nendobj\n", i+1, o)
	}

	xref := buf.Len()
	fmt.Fprintf(&buf, "xref\n0 %d\n0000000000 65535 f \n", len(objs)+1)
	for _, off := range offsets {
		fmt.Fprintf(&buf, "%010d 00000 n \n", off)
	}
	fmt.Fprintf(&buf, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(objs)+1, xref)

	return buf.Bytes()
}

const testPrintHTML = `<!DOCTYPE html>
<html>
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1.0">
<title>Test print</title>
<style>
	body { font-family: Arial, sans-serif; padding: 15px; }
	fieldset { display: inline-block; min-width: 420px; max-width: 100%; border: 1px solid #ccc; border-radius: 4px; }
	legend { font-weight: bold; padding: 0 10px; }
	table { width: 100%; }
	td:first-child { white-space: nowrap; padding-right: 10px; }
	input[type="text"], input[type="number"], select { padding: 5px; width: 260px; box-sizing: border-box; }
	button { padding: 8px 16px; background: #007bff; color: #fff; border: none; border-radius: 4px; cursor: pointer; }
	button:disabled { background: #999; cursor: default; }
	pre { background: #f5f5f5; padding: 10px; border-radius: 4px; white-space: pre-wrap; word-break: break-all; max-width: 640px; }
	.hint { color: #777; font-size: 12px; }
</style>
</head>
<body>
<fieldset>
<legend>Test print</legend>
<form id="f">
<table cellpadding="5" cellspacing="0" border="0">
	<tr><td>Printer:</td><td><select id="printer"><option value="">(system default)</option></select></td></tr>
	<tr id="procRow"><td>Print processor:</td><td><select id="print_processor"></select></td></tr>
	<tr><td>Copies:</td><td><input type="number" id="copies" min="1" value="1"></td></tr>
	<tr><td>Page list:</td><td><input type="text" id="page_list" placeholder="e.g. 1-3,5"></td></tr>
	<tr><td>Orientation:</td><td><select id="orientation"></select></td></tr>
	<tr><td>Duplex:</td><td><select id="duplex"></select></td></tr>
	<tr><td>Paper size:</td><td><input type="text" id="paper_size" list="papers" placeholder="e.g. A4"><datalist id="papers"><option>A3</option><option>A4</option><option>A5</option><option>Letter</option><option>Legal</option></datalist></td></tr>
	<tr><td>Other options:</td><td><input type="text" id="other_options"></td></tr>
	<tr><td>Other settings:</td><td><input type="text" id="other_settings"></td></tr>
	<tr><td>Delete after print:</td><td><input type="checkbox" id="delete_after_print" checked></td></tr>
	<tr><td></td><td><button type="submit" id="go">Print</button> <span class="hint" id="state"></span></td></tr>
</table>
</form>
</fieldset>
<pre id="out" hidden></pre>
<script>
var OS = "__OS__";
var processor = "__PROCESSOR__";
var $ = function (id) { return document.getElementById(id); };
// If the page was opened as http://user:pass@host/..., relative fetch() URLs
// inherit the credentials and the browser rejects them. Build absolute URLs
// from location.origin (which has none) instead.
var U = function (path) { return location.origin + path; };

// Option values differ per backend: they are passed straight to lp / Sumatra.
var CHOICES = {
	"cups": {
		orientation: [["", "(default)"], ["portrait", "Portrait"], ["landscape", "Landscape"]],
		duplex: [["", "(default)"], ["sides=one-sided", "Off"], ["sides=two-sided-long-edge", "Long edge"], ["sides=two-sided-short-edge", "Short edge"]]
	},
	"ghostscript": {
		orientation: [["", "(default)"], ["portrait", "Portrait"], ["landscape", "Landscape"]],
		duplex: [["", "(not supported)"]]
	},
	"sumatra-pdf": {
		orientation: [["", "(default)"], ["portrait", "Portrait"], ["landscape", "Landscape"]],
		duplex: [["", "(default)"], ["simplex", "Off"], ["duplexlong", "Long edge"], ["duplexshort", "Short edge"]]
	}
};

function fill(sel, items) {
	sel.innerHTML = "";
	items.forEach(function (it) {
		var o = document.createElement("option");
		o.value = it[0]; o.textContent = it[1];
		sel.appendChild(o);
	});
}

function applyProcessor() {
	var p = OS === "windows" ? $("print_processor").value : "cups";
	fill($("orientation"), CHOICES[p].orientation);
	fill($("duplex"), CHOICES[p].duplex);
}

if (OS === "windows") {
	fill($("print_processor"), [["ghostscript", "Ghostscript"], ["sumatra-pdf", "Sumatra-PDF"]]);
	$("print_processor").value = processor;
	$("print_processor").onchange = applyProcessor;
} else {
	$("procRow").hidden = true;
}
applyProcessor();

fetch(U("/printer-info")).then(function (r) { return r.json(); }).then(function (j) {
	// "data" is an object keyed by printer name, not an array.
	var list = Array.isArray(j.data) ? j.data : Object.keys(j.data || {}).map(function (k) { return j.data[k]; });
	list.forEach(function (p) {
		var o = document.createElement("option");
		o.value = p.name;
		o.textContent = p.name + (String(p.default).toLowerCase() === "true" ? " (default)" : "");
		$("printer").appendChild(o);
	});
}).catch(function (e) { show("Could not load printers: " + e); });

function show(text) {
	$("out").hidden = false;
	$("out").textContent = text;
}

$("f").onsubmit = function (ev) {
	ev.preventDefault();
	$("go").disabled = true;
	$("out").hidden = true;

	Promise.resolve(U("/test-print/sample.pdf")).then(function (url) {

		// overwrite: delete the previous sample.pdf first instead of saving sample(1).pdf.
		var body = { file_url: url, overwrite: true, delete_after_print: $("delete_after_print").checked };
		["print_processor", "page_list", "orientation", "duplex", "paper_size", "other_options", "other_settings"].forEach(function (k) {
			var v = $(k).value.trim();
			if (v && !(k === "print_processor" && OS !== "windows")) body[k] = v;
		});
		if ($("printer").value) body.printer_name = $("printer").value;
		var c = parseInt($("copies").value, 10);
		if (c > 1) body.copies = c;

		$("state").textContent = "Printing...";
		return fetch(U("/print"), {
			method: "POST",
			headers: { "Content-Type": "application/json" },
			body: JSON.stringify(body)
		});
	}).then(function (r) { return r.text(); })
	.then(show)
	.catch(function (e) { show(String(e.message || e)); })
	.then(function () { $("go").disabled = false; $("state").textContent = ""; });
};
</script>
</body>
</html>
`
