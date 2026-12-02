// Command cockpit is the CLI for the startup jobs cockpit.
package main

import (
	"fmt"
	"os"
)

func main() {
	fmt.Fprintln(os.Stderr, "cockpit: no commands yet")
	os.Exit(2)
}
