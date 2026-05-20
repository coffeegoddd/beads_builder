package main

import (
	"bytes"
	"flag"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/brianvoe/gofakeit/v7"
)

const (
	numLabels   = 50
	numComments = 100
)

// nonEpicTypes is the set of bd's built-in issue types excluding "epic".
// Custom types are not supported by this builder.
var nonEpicTypes = map[string]struct{}{
	"bug":      {},
	"feature":  {},
	"task":     {},
	"chore":    {},
	"decision": {},
}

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

	if err := runInit(bd, absDir, *host, *port); err != nil {
		log.Fatalf("bd init failed: %v", err)
	}

	gofakeit.Seed(0) // 0 = random seed
	fmt.Printf("Initialized beads repo at %s (dolt sql-server %s:%d)\n", absDir, *host, *port)

	kind := randomKind()
	title := gofakeit.Sentence(8)
	epicID, totals, err := buildEpicTree(bd, absDir, kind, title)
	if err != nil {
		log.Fatalf("building epic tree: %v", err)
	}
	fmt.Printf("Built %s-kind epic tree rooted at %s: %d children, %d grandchildren (%d beads total)\n",
		kind, epicID, totals.children, totals.grandchildren, totals.beads)
}

func randomKind() string {
	if gofakeit.Bool() {
		return "wisp"
	}
	return "issue"
}

type treeTotals struct {
	children      int
	grandchildren int
	beads         int
}

// buildEpicTree creates a 3-level bead tree:
//   - 1 epic (root)
//   - 5 children of the epic; at least one child is blocked by a sibling
//   - For each child, a random 10–50 grandchildren; at least 5 are blocked
//     by other grandchildren in the same subtree
//
// Every bead — root, children, grandchildren — gets the full fixture set
// (long description, 50 labels, 100 comments). Children and grandchildren
// pick a random non-epic type. kind is "issue" for normal beads or "wisp"
// for ephemeral ones and is applied uniformly to every bead in the tree.
//
// Returns the epic ID and bead count totals.
func buildEpicTree(bd, dir, kind, epicTitle string) (string, treeTotals, error) {
	var totals treeTotals

	epicID, err := createEpic(bd, dir, kind, epicTitle)
	if err != nil {
		return "", totals, fmt.Errorf("epic: %w", err)
	}
	totals.beads++

	const numChildren = 5
	children := make([]string, numChildren)
	for i := 0; i < numChildren; i++ {
		id, err := createBead(bd, dir, randomNonEpicType(), kind, gofakeit.Sentence(8))
		if err != nil {
			return "", totals, fmt.Errorf("child %d: %w", i, err)
		}
		if err := linkChild(bd, dir, epicID, id); err != nil {
			return "", totals, fmt.Errorf("linking child %d to epic: %w", i, err)
		}
		children[i] = id
		totals.children++
		totals.beads++
	}

	// At least one child blocked: children[0] blocks children[1].
	if err := linkBlocks(bd, dir, children[0], children[1]); err != nil {
		return "", totals, fmt.Errorf("blocking child[1] with child[0]: %w", err)
	}

	for ci, childID := range children {
		n := gofakeit.IntRange(10, 50)
		grandkids := make([]string, n)
		for j := 0; j < n; j++ {
			id, err := createBead(bd, dir, randomNonEpicType(), kind, gofakeit.Sentence(8))
			if err != nil {
				return "", totals, fmt.Errorf("grandchild %d.%d: %w", ci, j, err)
			}
			if err := linkChild(bd, dir, childID, id); err != nil {
				return "", totals, fmt.Errorf("linking grandchild %d.%d: %w", ci, j, err)
			}
			grandkids[j] = id
			totals.grandchildren++
			totals.beads++
		}

		// At least 5 blocked: have each of the first 5 grandchildren blocked
		// by a sibling further down the list. The (j+5) offset is safe because
		// n >= 10 by construction.
		for j := 0; j < 5; j++ {
			if err := linkBlocks(bd, dir, grandkids[j+5], grandkids[j]); err != nil {
				return "", totals, fmt.Errorf("blocking grandchild %d.%d: %w", ci, j, err)
			}
		}
	}

	return epicID, totals, nil
}

func randomNonEpicType() string {
	types := []string{"bug", "feature", "task", "chore", "decision"}
	return types[gofakeit.IntRange(0, len(types)-1)]
}

func runInit(bd, dir, host string, port int) error {
	cmd := exec.Command(
		bd,
		"init",
		"--server",
		"--external",
		"--non-interactive",
		"--server-host", host,
		"--server-port", strconv.Itoa(port),
	)
	cmd.Dir = dir
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	cmd.Stdin = os.Stdin
	return cmd.Run()
}

// createEpic creates an epic bead with a long description and 50 labels, then
// adds 100 comments. kind is "issue" for a regular epic or "wisp" for an
// ephemeral one. Returns the new bead's ID.
func createEpic(bd, dir, kind, title string) (string, error) {
	return createBeadOfType(bd, dir, "epic", kind, title)
}

// createBead creates a non-epic bead with the same fixtures as createEpic:
// a long description, 50 labels, and 100 comments. beadType must be one of
// bug|feature|task|chore|decision (i.e. not "epic"). kind is "issue" or
// "wisp". Returns the new bead's ID.
func createBead(bd, dir, beadType, kind, title string) (string, error) {
	if beadType == "epic" {
		return "", fmt.Errorf("createBead does not create epics; use createEpic")
	}
	if _, ok := nonEpicTypes[beadType]; !ok {
		return "", fmt.Errorf("unsupported bead type %q (want bug|feature|task|chore|decision)", beadType)
	}
	return createBeadOfType(bd, dir, beadType, kind, title)
}

// createBeadOfType is the shared implementation behind createEpic and createBead.
// It creates a bead of the given type and kind and populates it with fake
// labels, description, and comments.
func createBeadOfType(bd, dir, beadType, kind, title string) (string, error) {
	description := fakeDescription()
	labels := fakeLabels(numLabels)

	args := []string{
		"create",
		"--type", beadType,
		"--silent",
		"--title", title,
		"--labels", strings.Join(labels, ","),
		"--body-file", "-",
	}
	if kind == "wisp" {
		args = append(args, "--ephemeral")
	}

	cmd := exec.Command(bd, args...)
	cmd.Dir = dir
	cmd.Stdin = strings.NewReader(description)
	cmd.Stderr = os.Stderr
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("bd create: %w", err)
	}
	id := strings.TrimSpace(string(out))
	if id == "" {
		return "", fmt.Errorf("bd create returned no issue ID")
	}

	for i := 0; i < numComments; i++ {
		text := fakeComment()
		if err := addComment(bd, dir, id, text); err != nil {
			return "", fmt.Errorf("adding comment %d/%d: %w", i+1, numComments, err)
		}
	}
	return id, nil
}

// linkChild attaches childID as a child of parentID by creating a parent-child
// dependency edge. Composable: call repeatedly to build multi-level hierarchies
// (e.g. epic → task → sub-task).
func linkChild(bd, dir, parentID, childID string) error {
	return addDep(bd, dir, childID, parentID, "parent-child")
}

// linkBlocks records that blockerID blocks blockedID — i.e. blockedID cannot
// proceed until blockerID is closed. Reads naturally as "blocker blocks blocked".
func linkBlocks(bd, dir, blockerID, blockedID string) error {
	return addDep(bd, dir, blockedID, blockerID, "blocks")
}

// addDep is the shared implementation behind linkChild / linkBlocks. It runs
// `bd dep add <issue-id> <depends-on-id> --type <depType>`, where the first
// argument is the dependent side and the second is the dependency target.
func addDep(bd, dir, issueID, dependsOnID, depType string) error {
	cmd := exec.Command(bd, "dep", "add", issueID, dependsOnID, "--type", depType)
	cmd.Dir = dir
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	cmd.Stdout = os.Stdout
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("%w: %s", err, stderr.String())
	}
	return nil
}

func addComment(bd, dir, id, text string) error {
	cmd := exec.Command(bd, "comment", id, "--stdin")
	cmd.Dir = dir
	cmd.Stdin = strings.NewReader(text)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("%w: %s", err, stderr.String())
	}
	return nil
}

func fakeDescription() string {
	var sb strings.Builder
	sb.WriteString("# ")
	sb.WriteString(gofakeit.Sentence(8))
	sb.WriteString("\n\n")
	for i := 0; i < 10; i++ {
		sb.WriteString(gofakeit.Paragraph(3, 6, 14, " "))
		sb.WriteString("\n\n")
	}
	return sb.String()
}

func fakeLabels(n int) []string {
	seen := make(map[string]struct{}, n)
	out := make([]string, 0, n)
	for len(out) < n {
		raw := strings.ToLower(gofakeit.HipsterWord() + "-" + gofakeit.HipsterWord())
		label := sanitizeLabel(raw)
		if label == "" {
			continue
		}
		if _, dup := seen[label]; dup {
			continue
		}
		seen[label] = struct{}{}
		out = append(out, label)
	}
	return out
}

func sanitizeLabel(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '-':
			b.WriteRune(r)
		case r == ' ', r == '_':
			b.WriteRune('-')
		}
	}
	return strings.Trim(b.String(), "-")
}

func fakeComment() string {
	return gofakeit.Paragraph(2, 4, 12, " ")
}
