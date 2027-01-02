// Command nsiscrc stamps an NSIS installer executable with a deferred IEEE
// CRC-32 trailer (WMCRC32\x01 + uint32 little-endian) covering bytes [512..EOF)
// so setup UI startup and UAC elevation skip upfront full-file hashing and
// verify installer integrity right before extracting files in InstFiles.
package main

import (
	"fmt"
	"os"

	"github.com/rainchan/webmux/internal/tray/traysys"
)

func main() {
	if len(os.Args) != 2 || os.Args[1] == "" {
		_, _ = fmt.Fprintln(os.Stderr, "usage: nsiscrc <installer.exe>")
		os.Exit(2)
	}
	sum, err := traysys.StampInstallerCRC(os.Args[1])
	if err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "nsiscrc: %v\n", err)
		os.Exit(1)
	}
	_, _ = fmt.Fprintf(os.Stdout, "nsiscrc: stamped %s (CRC32=0x%08x)\n", os.Args[1], sum)
}
