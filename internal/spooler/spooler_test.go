package spooler

import "testing"

func TestDetectVirtualPrinter(t *testing.T) {
	virtualCases := []struct {
		name, port, driver string
	}{
		{"OneNote for Windows 10", "Microsoft.Office.OneNote_16001", "Microsoft Software Printer Driver"},
		{"OneNote (Desktop)", "nul:", "Send to Microsoft OneNote 16 Driver"},
		{"Microsoft Print to PDF", "PORTPROMPT:", "Microsoft Print To PDF"},
		{"Microsoft XPS Document Writer", "PORTPROMPT:", "Microsoft XPS Document Writer v4"},
		{"Fax", "SHRFAX:", "Microsoft Shared Fax Driver"},
		{"Adobe PDF", "Documents\\*.pdf", "Adobe PDF Converter"},
	}
	for _, tc := range virtualCases {
		if !DetectVirtualPrinter(tc.name, tc.port, tc.driver) {
			t.Errorf("expected virtual printer for %q (%q / %q)", tc.name, tc.port, tc.driver)
		}
	}

	physicalCases := []struct {
		name, port, driver string
	}{
		{"EPSON LX-310 ESC/P", "USB001", "EPSON LX-310 ESC/P"},
		{"ZDesigner ZD220-203dpi ZPL", "USB002", "ZDesigner ZD220-203dpi ZPL"},
		{"HP LaserJet Pro M404dn", "192.168.1.50", "HP Universal Printing PCL 6"},
		{"POS-80 Thermal", "COM4", "Generic / Text Only"},
	}
	for _, tc := range physicalCases {
		if DetectVirtualPrinter(tc.name, tc.port, tc.driver) {
			t.Errorf("expected physical printer for %q (%q / %q)", tc.name, tc.port, tc.driver)
		}
	}
}
