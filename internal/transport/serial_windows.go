//go:build windows

package transport

import (
	"fmt"
	"sort"
	"strings"
	"syscall"
	"unsafe"
)

const (
	hkeyLocalMachine = 0x80000002
	keyRead          = 0x20019
	errorNoMoreItems = 259
)

var (
	modKernel32         = syscall.NewLazyDLL("kernel32.dll")
	procGetCommState    = modKernel32.NewProc("GetCommState")
	procSetCommState    = modKernel32.NewProc("SetCommState")
	procSetCommTimeouts = modKernel32.NewProc("SetCommTimeouts")
	procPurgeComm       = modKernel32.NewProc("PurgeComm")

	modAdvapi32       = syscall.NewLazyDLL("advapi32.dll")
	procRegOpenKeyExW = modAdvapi32.NewProc("RegOpenKeyExW")
	procRegEnumValueW = modAdvapi32.NewProc("RegEnumValueW")
	procRegCloseKey   = modAdvapi32.NewProc("RegCloseKey")
)

type winDCB struct {
	DCBlength  uint32
	BaudRate   uint32
	Flags      uint32
	wReserved  uint16
	XonLim     uint16
	XoffLim    uint16
	ByteSize   byte
	Parity     byte
	StopBits   byte
	XonChar    byte
	XoffChar   byte
	ErrorChar  byte
	EofChar    byte
	EvtChar    byte
	wReserved1 uint16
}

type winCommTimeouts struct {
	ReadIntervalTimeout         uint32
	ReadTotalTimeoutMultiplier  uint32
	ReadTotalTimeoutConstant    uint32
	WriteTotalTimeoutMultiplier uint32
	WriteTotalTimeoutConstant   uint32
}

func listOSSerialPorts() ([]SerialPortInfo, error) {
	subKey, _ := syscall.UTF16PtrFromString(`HARDWARE\DEVICEMAP\SERIALCOMM`)
	var hKey uintptr
	ret, _, _ := procRegOpenKeyExW.Call(
		uintptr(hkeyLocalMachine),
		uintptr(unsafe.Pointer(subKey)),
		0,
		uintptr(keyRead),
		uintptr(unsafe.Pointer(&hKey)),
	)
	if ret != 0 {
		// Registry key may not exist if no COM ports are attached
		return []SerialPortInfo{}, nil
	}
	defer procRegCloseKey.Call(hKey)

	ports := make([]SerialPortInfo, 0)
	for index := uint32(0); ; index++ {
		nameBuf := make([]uint16, 256)
		nameLen := uint32(len(nameBuf))
		dataBuf := make([]uint16, 256)
		dataBytes := uint32(len(dataBuf) * 2)
		var valType uint32

		r, _, _ := procRegEnumValueW.Call(
			hKey,
			uintptr(index),
			uintptr(unsafe.Pointer(&nameBuf[0])),
			uintptr(unsafe.Pointer(&nameLen)),
			0,
			uintptr(unsafe.Pointer(&valType)),
			uintptr(unsafe.Pointer(&dataBuf[0])),
			uintptr(unsafe.Pointer(&dataBytes)),
		)
		if r == errorNoMoreItems || r != 0 {
			break
		}
		devName := syscall.UTF16ToString(nameBuf[:nameLen])
		portName := syscall.UTF16ToString(dataBuf)
		if portName != "" {
			ports = append(ports, SerialPortInfo{
				Port:   portName,
				Device: devName,
			})
		}
	}

	sort.Slice(ports, func(i, j int) bool {
		return ports[i].Port < ports[j].Port
	})
	return ports, nil
}

func writeOSSerial(portName string, baudRate int, data []byte) error {
	p := strings.TrimSpace(portName)
	if p == "" {
		return fmt.Errorf("nama COM port kosong")
	}
	if !strings.HasPrefix(p, `\\.\`) {
		p = `\\.\` + p
	}
	if baudRate <= 0 {
		baudRate = 9600
	}

	pathPtr, err := syscall.UTF16PtrFromString(p)
	if err != nil {
		return fmt.Errorf("COM port tidak valid: %w", err)
	}

	handle, err := syscall.CreateFile(
		pathPtr,
		syscall.GENERIC_READ|syscall.GENERIC_WRITE,
		0,
		nil,
		syscall.OPEN_EXISTING,
		syscall.FILE_ATTRIBUTE_NORMAL,
		0,
	)
	if err != nil {
		return fmt.Errorf("gagal membuka %s: %w", portName, err)
	}
	defer syscall.CloseHandle(handle)

	var dcb winDCB
	dcb.DCBlength = uint32(unsafe.Sizeof(dcb))
	if r1, _, _ := procGetCommState.Call(uintptr(handle), uintptr(unsafe.Pointer(&dcb))); r1 != 0 {
		dcb.BaudRate = uint32(baudRate)
		dcb.ByteSize = 8
		dcb.Parity = 0   // NOPARITY
		dcb.StopBits = 0 // ONESTOPBIT
		dcb.Flags |= 0x00000001
		procSetCommState.Call(uintptr(handle), uintptr(unsafe.Pointer(&dcb)))
	}

	timeouts := winCommTimeouts{
		ReadIntervalTimeout:         50,
		ReadTotalTimeoutConstant:    500,
		ReadTotalTimeoutMultiplier:  10,
		WriteTotalTimeoutConstant:   5000,
		WriteTotalTimeoutMultiplier: 10,
	}
	procSetCommTimeouts.Call(uintptr(handle), uintptr(unsafe.Pointer(&timeouts)))
	// Purge stale buffers (PURGE_TXCLEAR | PURGE_RXCLEAR = 0x000C)
	procPurgeComm.Call(uintptr(handle), 0x000C)

	offset := 0
	for offset < len(data) {
		var written uint32
		if err := syscall.WriteFile(handle, data[offset:], &written, nil); err != nil {
			return fmt.Errorf("gagal menulis ke %s pada byte %d: %w", portName, offset, err)
		}
		if written == 0 {
			return fmt.Errorf("0 byte tertulis ke %s", portName)
		}
		offset += int(written)
	}
	return nil
}
