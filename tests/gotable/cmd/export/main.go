// Command export writes normalized Go declarations for the CLI.
package main

import (
	"log"
	"os"

	"example.org/kiosk"
)

func export() error {
	if len(os.Args) == 2 {
		switch os.Args[1] {
		case "escape":
			return kiosk.SilentEscape.Write(os.Stdout)
		case "silent-cancel":
			return kiosk.SilentCancel.Write(os.Stdout)
		case "old":
			return kiosk.Order.Write(os.Stdout)
		case "new", "unsafe":
			return kiosk.Candidate(os.Args[1] == "unsafe").Write(os.Stdout)
		}
	}
	if len(os.Args) != 1 {
		log.Fatal("expected escape, silent-cancel, old, new, unsafe or no argument for transfer")
	}
	table, err := kiosk.Transfer.Flatten()
	if err != nil {
		return err
	}
	return table.Write(os.Stdout)
}

func main() {
	if err := export(); err != nil {
		log.Fatal(err)
	}
}
