// Copyright (c) 2026 PlakarKorp
// ISC License (see LICENSE)

// badge prints the seeded administrator's v2 token.
package main

import (
	"fmt"
	"os"

	"github.com/PlakarKorp/QA/plakman/api/harness"
)

func main() {
	inst, err := harness.Connect()
	if err != nil {
		fmt.Fprintf(os.Stderr, "badge: %v\n", err)
		os.Exit(1)
	}
	v2, err := harness.LoginV2(inst)
	if err != nil {
		fmt.Fprintf(os.Stderr, "badge: %v\n", err)
		os.Exit(1)
	}
	fmt.Println(v2.Token)
}
