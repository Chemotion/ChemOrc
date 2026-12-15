// Command table prints chemOrc's privilege table (core.PrivilegeSets) for
// tools/privileges/determine.sh, so that the script tests what chemOrc writes
// instead of a copy of the sets:
//
//	go run ./tools/privileges/table sets       one line per service: service, image, digest, cap_add (comma-separated, "-" for none), "payload" when compose.yml hardens it itself
//	go run ./tools/privileges/table orc        the keys chemOrc writes into compose.orc.yml with minimal privileges, for every service of the table
package main

import (
	"fmt"
	"os"
	"strings"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/compose"
)

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: table sets|orc")
		os.Exit(2)
	}
	switch os.Args[1] {
	case "sets":
		for _, set := range core.PrivilegeSets {
			caps := strings.Join(set.CapAdd, ",")
			if caps == "" {
				caps = "-"
			}
			where := "orc"
			if set.InPayload {
				where = "payload"
			}
			fmt.Printf("%s\t%s\t%s\t%s\t%s\n", set.Service, set.Image, set.Digest, caps, where)
		}
	case "orc":
		var services []string
		for _, set := range core.PrivilegeSets {
			if !set.InPayload {
				services = append(services, set.Service)
			}
		}
		out, err := compose.PrivilegesCompose(services)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		fmt.Print(out)
	default:
		fmt.Fprintln(os.Stderr, "usage: table sets|orc")
		os.Exit(2)
	}
}
