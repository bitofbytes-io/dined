// Command tzsmoke prints the Eastern zone abbreviations for a winter and a
// summer instant. The embedded-timezone smoke test runs it in a chroot that
// has no system zoneinfo files and no Go installation.
package main

import (
	"fmt"
	"time"

	"github.com/bitofbytes-io/dined/internal/apptime"
)

func main() {
	loc := apptime.EasternLocation()
	winter, _ := time.Date(2026, time.January, 15, 12, 0, 0, 0, time.UTC).In(loc).Zone()
	summer, _ := time.Date(2026, time.July, 15, 12, 0, 0, 0, time.UTC).In(loc).Zone()
	fmt.Printf("%s %s %s\n", loc, winter, summer)
}
