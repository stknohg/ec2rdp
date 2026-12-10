//go:build windows

package connector

import (
	"encoding/binary"
	"errors"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	afInet6 = 23 // AF_INET6 (windows.AF_INET is 2)

	// TCP_TABLE_OWNER_PID_ALL: all TCP connections with owning PID.
	tcpTableOwnerPidAll = 5
	// MIB_TCP_STATE_ESTAB
	mibTCPStateEstab = 5

	errorInsufficientBuffer = 122 // ERROR_INSUFFICIENT_BUFFER

	// sizes of table rows (bytes)
	tcpRowOwnerPidSize  = 24 // 6 x uint32
	tcp6RowOwnerPidSize = 56 // 16+4+4+16+4+4+4+4
)

var (
	modIphlpapi             = windows.NewLazySystemDLL("iphlpapi.dll")
	procGetExtendedTcpTable = modIphlpapi.NewProc("GetExtendedTcpTable")
)

// hasEstablishedTCP reports whether the process has at least one ESTABLISHED TCP connection (IPv4 or IPv6).
func hasEstablishedTCP(pid uint32) (bool, error) {
	var firstErr error
	for _, family := range []uint32{windows.AF_INET, afInet6} {
		buf, err := getTCPTable(family)
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		var found bool
		if family == windows.AF_INET {
			found = scanTCP4Table(buf, pid)
		} else {
			found = scanTCP6Table(buf, pid)
		}
		if found {
			return true, nil
		}
	}
	return false, firstErr
}

// getTCPTable calls GetExtendedTcpTable, growing the buffer as needed.
func getTCPTable(family uint32) ([]byte, error) {
	var size uint32
	var buf []byte
	for i := 0; i < 8; i++ {
		var p unsafe.Pointer
		if len(buf) > 0 {
			p = unsafe.Pointer(&buf[0])
		}
		r, _, _ := procGetExtendedTcpTable.Call(
			uintptr(p),
			uintptr(unsafe.Pointer(&size)),
			0, // sorted = FALSE
			uintptr(family),
			tcpTableOwnerPidAll,
			0,
		)
		switch r {
		case 0:
			return buf[:size], nil
		case errorInsufficientBuffer:
			// size now holds the required size; add slack as the table may grow between calls.
			buf = make([]byte, size+size/8+64)
			size = uint32(len(buf))
		default:
			return nil, windows.Errno(r)
		}
	}
	return nil, errors.New("GetExtendedTcpTable: buffer size kept changing")
}

// scanTCP4Table parses MIB_TCPTABLE_OWNER_PID.
func scanTCP4Table(buf []byte, pid uint32) bool {
	if len(buf) < 4 {
		return false
	}
	n := int(binary.LittleEndian.Uint32(buf[0:4]))
	rows := buf[4:]
	for i := 0; i < n; i++ {
		off := i * tcpRowOwnerPidSize
		if off+tcpRowOwnerPidSize > len(rows) {
			return false
		}
		row := rows[off : off+tcpRowOwnerPidSize]
		// state, localAddr, localPort, remoteAddr, remotePort, owningPid
		state := binary.LittleEndian.Uint32(row[0:4])
		owner := binary.LittleEndian.Uint32(row[20:24])
		if state == mibTCPStateEstab && owner == pid {
			return true
		}
	}
	return false
}

// scanTCP6Table parses MIB_TCP6TABLE_OWNER_PID.
func scanTCP6Table(buf []byte, pid uint32) bool {
	if len(buf) < 4 {
		return false
	}
	n := int(binary.LittleEndian.Uint32(buf[0:4]))
	rows := buf[4:]
	for i := 0; i < n; i++ {
		off := i * tcp6RowOwnerPidSize
		if off+tcp6RowOwnerPidSize > len(rows) {
			return false
		}
		row := rows[off : off+tcp6RowOwnerPidSize]
		// localAddr[16], localScopeId, localPort, remoteAddr[16], remoteScopeId, remotePort, state, owningPid
		state := binary.LittleEndian.Uint32(row[48:52])
		owner := binary.LittleEndian.Uint32(row[52:56])
		if state == mibTCPStateEstab && owner == pid {
			return true
		}
	}
	return false
}

// waitForEstablishedTCP polls until the process has an ESTABLISHED TCP connection.
// It returns false if exited is closed or the timeout elapses first.
func waitForEstablishedTCP(pid uint32, exited <-chan struct{}, timeout, interval time.Duration) bool {
	deadline := time.NewTimer(timeout)
	defer deadline.Stop()
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-exited:
			return false
		default:
		}
		if ok, err := hasEstablishedTCP(pid); err == nil && ok {
			return true
		}
		select {
		case <-exited:
			return false
		case <-deadline.C:
			return false
		case <-ticker.C:
		}
	}
}
