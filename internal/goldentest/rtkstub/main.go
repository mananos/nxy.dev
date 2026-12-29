// Command rtkstub stands in for the real rtk in the golden tests: it answers `rewrite <cmd>`
// from a JSON table ($NXY_GOLDEN_RTK_TABLE: {"<asked>": {"code": N, "stdout": "..."}}) and
// `gain ... --format json` with the file in $NXY_GOLDEN_RTK_GAIN (exit 1 when unset).
package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
	"time"
)

type answer struct {
	Code   int    `json:"code"`
	Stdout string `json:"stdout"`
}

func main() {
	args := os.Args[1:]
	if len(args) == 1 && args[0] == "--version" {
		fmt.Println("rtk 0.0.0-golden")
		return
	}
	if len(args) >= 3 && args[0] == "gain" && args[len(args)-2] == "--format" && args[len(args)-1] == "json" {
		data, err := os.ReadFile(os.Getenv("NXY_GOLDEN_RTK_GAIN"))
		if err != nil {
			os.Exit(1)
		}
		fmt.Print(string(data))
		return
	}
	// `pipe -f <filter>` keeps the lines of the input with FAIL, after the name of
	// the filter; the filter "sleep" never answers in time, "none" says nothing
	// and "unknown" fails.
	if len(args) == 3 && args[0] == "pipe" && args[1] == "-f" {
		switch args[2] {
		case "sleep":
			time.Sleep(10 * time.Second)
		case "none":
			return
		case "unknown":
			os.Exit(1)
		}
		in, _ := io.ReadAll(os.Stdin)
		fmt.Println("stub " + args[2])
		for _, line := range strings.Split(string(in), "\n") {
			if strings.Contains(line, "FAIL") {
				fmt.Println(line)
			}
		}
		return
	}
	if len(args) == 2 && args[0] == "rewrite" {
		data, err := os.ReadFile(os.Getenv("NXY_GOLDEN_RTK_TABLE"))
		if err != nil {
			os.Exit(1)
		}
		var table map[string]answer
		if json.Unmarshal(data, &table) != nil {
			os.Exit(1)
		}
		a, ok := table[args[1]]
		if !ok {
			os.Exit(1)
		}
		fmt.Print(a.Stdout)
		os.Exit(a.Code)
	}
	os.Exit(1)
}
