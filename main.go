package main

import (
	"flag"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
)

func main() {
	dir := flag.String("dir", "", "directory in which to create the beads repo")
	host := flag.String("host", "", "dolt sql-server host (e.g. 127.0.0.1)")
	port := flag.Int("port", 0, "dolt sql-server port")
	flag.Parse()

	if *dir == "" || *host == "" || *port <= 0 {
		flag.Usage()
		log.Fatal("--dir, --host, and --port are required")
	}

	bd, err := exec.LookPath("bd")
	if err != nil {
		log.Fatalf("could not find 'bd' on PATH: %v", err)
	}

	absDir, err := filepath.Abs(*dir)
	if err != nil {
		log.Fatalf("resolving dir: %v", err)
	}
	if err := os.MkdirAll(absDir, 0o755); err != nil {
		log.Fatalf("creating dir: %v", err)
	}

	cmd := exec.Command(
		bd,
		"-C", absDir,
		"init",
		"--server",
		"--external",
		"--non-interactive",
		"--server-host", *host,
		"--server-port", strconv.Itoa(*port),
	)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	cmd.Stdin = os.Stdin
	if err := cmd.Run(); err != nil {
		log.Fatalf("bd init failed: %v", err)
	}

	fmt.Printf("Initialized beads repo at %s (dolt sql-server %s:%d)\n", absDir, *host, *port)
}
