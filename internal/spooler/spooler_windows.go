//go:build windows

package spooler

import (
	"fmt"
	"strings"
	"syscall"
	"unsafe"
)

const (
	printerEnumLocal       = 0x00000002
	printerEnumConnections = 0x00000004

	printerAttributeWorkOffline = 0x00000400

	printerStatusPaused   = 0x00000001
	printerStatusError    = 0x00000002
	printerStatusPaperJam = 0x00000008
	printerStatusPaperOut = 0x00000010
	printerStatusOffline  = 0x00000080
)

var (
	modWinspool         = syscall.NewLazyDLL("winspool.drv")
	procEnumPrintersW   = modWinspool.NewProc("EnumPrintersW")
	procGetDefPrinterW  = modWinspool.NewProc("GetDefaultPrinterW")
	procOpenPrinterW    = modWinspool.NewProc("OpenPrinterW")
	procClosePrinter    = modWinspool.NewProc("ClosePrinter")
	procStartDocPrinter = modWinspool.NewProc("StartDocPrinterW")
	procEndDocPrinter   = modWinspool.NewProc("EndDocPrinter")
	procStartPage       = modWinspool.NewProc("StartPagePrinter")
	procEndPage         = modWinspool.NewProc("EndPagePrinter")
	procWritePrinter    = modWinspool.NewProc("WritePrinter")
)

type docInfo1W struct {
	pDocName    *uint16
	pOutputFile *uint16
	pDatatype   *uint16
}

type printerInfo2W struct {
	pServerName         *uint16
	pPrinterName        *uint16
	pShareName          *uint16
	pPortName           *uint16
	pDriverName         *uint16
	pComment            *uint16
	pLocation           *uint16
	pDevMode            uintptr
	pSepFile            *uint16
	pPrintProcessor     *uint16
	pDatatype           *uint16
	pParameters         *uint16
	pSecurityDescriptor uintptr
	Attributes          uint32
	Priority            uint32
	DefaultPriority     uint32
	StartTime           uint32
	UntilTime           uint32
	Status              uint32
	cJobs               uint32
	AveragePPM          uint32
}

type windowsSpooler struct{}

// NewOS returns the native Windows Spooler backed by winspool.drv (RAW datatype).
func NewOS() Spooler {
	return &windowsSpooler{}
}

func (w *windowsSpooler) ListPrinters() ([]PrinterInfo, error) {
	defaultName := getDefaultPrinterName()

	flags := uint32(printerEnumLocal | printerEnumConnections)
	var needed, returned uint32

	// First call to determine required buffer size
	procEnumPrintersW.Call(
		uintptr(flags),
		0,
		2, // Level 2 (PRINTER_INFO_2W)
		0,
		0,
		uintptr(unsafe.Pointer(&needed)),
		uintptr(unsafe.Pointer(&returned)),
	)
	if needed == 0 {
		return []PrinterInfo{}, nil
	}

	buf := make([]byte, needed)
	r1, _, err := procEnumPrintersW.Call(
		uintptr(flags),
		0,
		2,
		uintptr(unsafe.Pointer(&buf[0])),
		uintptr(needed),
		uintptr(unsafe.Pointer(&needed)),
		uintptr(unsafe.Pointer(&returned)),
	)
	if r1 == 0 {
		return nil, fmt.Errorf("EnumPrintersW gagal: %w", err)
	}

	out := make([]PrinterInfo, 0, returned)
	elemSize := unsafe.Sizeof(printerInfo2W{})
	basePtr := unsafe.Pointer(&buf[0])

	for i := uint32(0); i < returned; i++ {
		info := (*printerInfo2W)(unsafe.Add(basePtr, uintptr(i)*elemSize))
		name := utf16PtrToString(info.pPrinterName)
		if name == "" {
			continue
		}
		port := utf16PtrToString(info.pPortName)
		driver := utf16PtrToString(info.pDriverName)
		statusStr, online := decodePrinterStatus(info.Attributes, info.Status)

		out = append(out, PrinterInfo{
			Name:      name,
			Port:      port,
			Driver:    driver,
			Status:    statusStr,
			Online:    online,
			IsDefault: strings.EqualFold(name, defaultName),
			IsVirtual: DetectVirtualPrinter(name, port, driver),
		})
	}
	return out, nil
}

func (w *windowsSpooler) WriteRaw(printerName, docName string, data []byte) error {
	if strings.TrimSpace(printerName) == "" {
		return fmt.Errorf("nama printer kosong")
	}
	if len(data) == 0 {
		return nil
	}
	if strings.TrimSpace(docName) == "" {
		docName = "UniversalPrinterServer RAW Job"
	}

	namePtr, err := syscall.UTF16PtrFromString(printerName)
	if err != nil {
		return fmt.Errorf("nama printer tidak valid: %w", err)
	}

	var handle uintptr
	r1, _, callErr := procOpenPrinterW.Call(
		uintptr(unsafe.Pointer(namePtr)),
		uintptr(unsafe.Pointer(&handle)),
		0,
	)
	if r1 == 0 {
		return fmt.Errorf("OpenPrinterW(%q) gagal: %w", printerName, callErr)
	}
	defer procClosePrinter.Call(handle)

	docPtr, _ := syscall.UTF16PtrFromString(docName)
	rawPtr, _ := syscall.UTF16PtrFromString("RAW")
	docInfo := docInfo1W{
		pDocName:    docPtr,
		pOutputFile: nil,
		pDatatype:   rawPtr,
	}

	jobID, _, callErr := procStartDocPrinter.Call(
		handle,
		1,
		uintptr(unsafe.Pointer(&docInfo)),
	)
	if jobID == 0 {
		return fmt.Errorf("StartDocPrinterW gagal: %w", callErr)
	}
	defer procEndDocPrinter.Call(handle)

	r1, _, callErr = procStartPage.Call(handle)
	if r1 == 0 {
		return fmt.Errorf("StartPagePrinter gagal: %w", callErr)
	}
	defer procEndPage.Call(handle)

	offset := 0
	for offset < len(data) {
		var written uint32
		chunk := data[offset:]
		r1, _, callErr = procWritePrinter.Call(
			handle,
			uintptr(unsafe.Pointer(&chunk[0])),
			uintptr(len(chunk)),
			uintptr(unsafe.Pointer(&written)),
		)
		if r1 == 0 {
			return fmt.Errorf("WritePrinter gagal di byte %d: %w", offset, callErr)
		}
		if written == 0 {
			return fmt.Errorf("WritePrinter menulis 0 byte pada %q", printerName)
		}
		offset += int(written)
	}

	return nil
}

func getDefaultPrinterName() string {
	var size uint32
	procGetDefPrinterW.Call(0, uintptr(unsafe.Pointer(&size)))
	if size == 0 {
		return ""
	}
	buf := make([]uint16, size)
	r1, _, _ := procGetDefPrinterW.Call(
		uintptr(unsafe.Pointer(&buf[0])),
		uintptr(unsafe.Pointer(&size)),
	)
	if r1 == 0 {
		return ""
	}
	return syscall.UTF16ToString(buf)
}

func decodePrinterStatus(attrs, status uint32) (string, bool) {
	if (attrs&printerAttributeWorkOffline) != 0 || (status&printerStatusOffline) != 0 {
		return "Offline", false
	}
	if (status & printerStatusPaperJam) != 0 {
		return "Paper Jam", false
	}
	if (status & printerStatusPaperOut) != 0 {
		return "Paper Out", false
	}
	if (status & printerStatusError) != 0 {
		return "Error", false
	}
	if (status & printerStatusPaused) != 0 {
		return "Paused", false
	}
	return "Online", true
}

func utf16PtrToString(p *uint16) string {
	if p == nil {
		return ""
	}
	const maxLen = 4096
	raw := unsafe.Slice(p, maxLen)
	n := 0
	for n < maxLen && raw[n] != 0 {
		n++
	}
	return syscall.UTF16ToString(raw[:n])
}
