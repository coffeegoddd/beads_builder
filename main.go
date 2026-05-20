package main

import (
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
	numLabels   = 10
	numComments = 10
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

func tracef(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "DUSTIN: "+format+"\n", args...)
}

func main() {
	dir := flag.String("dir", "", "directory in which to create the beads repo")
	host := flag.String("host", "", "dolt sql-server host (e.g. 127.0.0.1)")
	port := flag.Int("port", 0, "dolt sql-server port")
	n := flag.Int("n", 1, "number of issue+wisp tree-pair iterations to build")
	flag.Parse()

	tracef("main: dir=%q host=%q port=%d n=%d", *dir, *host, *port, *n)

	if *dir == "" || *host == "" || *port <= 0 {
		flag.Usage()
		tracef("main: missing required flags")
		log.Fatal("--dir, --host, and --port are required")
	}
	if *n <= 0 {
		tracef("main: invalid --n=%d", *n)
		log.Fatalf("--n must be > 0, got %d", *n)
	}

	bd, err := exec.LookPath("bd")
	if err != nil {
		tracef("main: exec.LookPath(\"bd\") failed: %v", err)
		log.Fatalf("could not find 'bd' on PATH: %v", err)
	}
	tracef("main: resolved bd binary to %s", bd)

	absDir, err := filepath.Abs(*dir)
	if err != nil {
		tracef("main: filepath.Abs(%q) failed: %v", *dir, err)
		log.Fatalf("resolving dir: %v", err)
	}
	tracef("main: absDir=%s", absDir)
	if err := os.MkdirAll(absDir, 0o755); err != nil {
		tracef("main: os.MkdirAll(%q) failed: %v", absDir, err)
		log.Fatalf("creating dir: %v", err)
	}

	if err := runInit(bd, absDir, *host, *port); err != nil {
		tracef("main: runInit failed: %v", err)
		log.Fatalf("bd init failed: %v", err)
	}

	gofakeit.Seed(0) // 0 = random seed
	fmt.Printf("Initialized beads repo at %s (dolt sql-server %s:%d)\n", absDir, *host, *port)

	for iter := 1; iter <= *n; iter++ {
		tracef("main: iteration %d/%d", iter, *n)
		for _, kind := range []string{"issue", "wisp"} {
			title := gofakeit.Sentence(8)
			tracef("main: building tree iter=%d kind=%q title=%q", iter, kind, title)
			epicID, totals, err := buildEpicTree(bd, absDir, kind, title)
			if err != nil {
				tracef("main: buildEpicTree(iter=%d, %s) failed: %v (totals so far: %+v)", iter, kind, err, totals)
				log.Fatalf("iter %d: building %s epic tree: %v", iter, kind, err)
			}
			fmt.Printf("[iter %d/%d] Built %s-kind epic tree rooted at %s: %d children, %d grandchildren (%d beads total)\n",
				iter, *n, kind, epicID, totals.children, totals.grandchildren, totals.beads)
		}
	}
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

	tracef("buildEpicTree: creating epic kind=%q title=%q", kind, epicTitle)
	epicID, err := createEpic(bd, dir, kind, epicTitle)
	if err != nil {
		tracef("buildEpicTree: createEpic failed: %v", err)
		return "", totals, fmt.Errorf("epic: %w", err)
	}
	totals.beads++
	tracef("buildEpicTree: epic created: %s", epicID)

	const numChildren = 5
	children := make([]string, numChildren)
	for i := 0; i < numChildren; i++ {
		ctype := randomNonEpicType()
		ctitle := gofakeit.Sentence(8)
		tracef("buildEpicTree: creating child %d/%d type=%q title=%q", i+1, numChildren, ctype, ctitle)
		id, err := createBead(bd, dir, ctype, kind, ctitle)
		if err != nil {
			tracef("buildEpicTree: createBead (child %d) failed: %v", i, err)
			return "", totals, fmt.Errorf("child %d: %w", i, err)
		}
		tracef("buildEpicTree: child %d created: %s; linking under epic %s", i, id, epicID)
		if err := linkChild(bd, dir, epicID, id); err != nil {
			tracef("buildEpicTree: linkChild (child %d %s -> %s) failed: %v", i, id, epicID, err)
			return "", totals, fmt.Errorf("linking child %d to epic: %w", i, err)
		}
		children[i] = id
		totals.children++
		totals.beads++
	}

	tracef("buildEpicTree: blocking child[1]=%s with child[0]=%s", children[1], children[0])
	if err := linkBlocks(bd, dir, children[0], children[1]); err != nil {
		tracef("buildEpicTree: linkBlocks (child[0] blocks child[1]) failed: %v", err)
		return "", totals, fmt.Errorf("blocking child[1] with child[0]: %w", err)
	}

	for ci, childID := range children {
		n := gofakeit.IntRange(10, 50)
		tracef("buildEpicTree: grandchildren for child %d (%s): n=%d", ci, childID, n)
		grandkids := make([]string, n)
		for j := 0; j < n; j++ {
			gtype := randomNonEpicType()
			gtitle := gofakeit.Sentence(8)
			tracef("buildEpicTree: creating grandchild %d.%d type=%q title=%q", ci, j, gtype, gtitle)
			id, err := createBead(bd, dir, gtype, kind, gtitle)
			if err != nil {
				tracef("buildEpicTree: createBead (grandchild %d.%d) failed: %v", ci, j, err)
				return "", totals, fmt.Errorf("grandchild %d.%d: %w", ci, j, err)
			}
			tracef("buildEpicTree: grandchild %d.%d created: %s; linking under child %s", ci, j, id, childID)
			if err := linkChild(bd, dir, childID, id); err != nil {
				tracef("buildEpicTree: linkChild (grandchild %d.%d %s -> %s) failed: %v", ci, j, id, childID, err)
				return "", totals, fmt.Errorf("linking grandchild %d.%d: %w", ci, j, err)
			}
			grandkids[j] = id
			totals.grandchildren++
			totals.beads++
		}

		for j := 0; j < 5; j++ {
			tracef("buildEpicTree: blocking grandkids[%d]=%s with grandkids[%d]=%s (subtree %d)", j, grandkids[j], j+5, grandkids[j+5], ci)
			if err := linkBlocks(bd, dir, grandkids[j+5], grandkids[j]); err != nil {
				tracef("buildEpicTree: linkBlocks (grandchild %d.%d) failed: %v", ci, j, err)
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
	args := []string{
		"init",
		"--server",
		"--external",
		"--non-interactive",
		"--server-host", host,
		"--server-port", strconv.Itoa(port),
	}
	tracef("runInit: dir=%s cmd=%s %s", dir, bd, strings.Join(args, " "))
	cmd := exec.Command(bd, args...)
	cmd.Dir = dir
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	cmd.Stdin = os.Stdin
	if err := cmd.Run(); err != nil {
		tracef("runInit: bd init failed: %v", err)
		return err
	}
	tracef("runInit: bd init succeeded")
	return nil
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
		tracef("createBead: rejecting beadType=epic")
		return "", fmt.Errorf("createBead does not create epics; use createEpic")
	}
	if _, ok := nonEpicTypes[beadType]; !ok {
		tracef("createBead: unsupported beadType=%q", beadType)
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
	tracef("createBeadOfType: dir=%s cmd=%s %s (desc len=%d, labels=%d)",
		dir, bd, strings.Join(args, " "), len(description), len(labels))

	cmd := exec.Command(bd, args...)
	cmd.Dir = dir
	cmd.Stdin = strings.NewReader(description)
	cmd.Stderr = os.Stderr
	out, err := cmd.Output()
	if err != nil {
		tracef("createBeadOfType: bd create failed: %v (stdout=%q)", err, string(out))
		return "", fmt.Errorf("bd create: %w", err)
	}
	id := strings.TrimSpace(string(out))
	if id == "" {
		tracef("createBeadOfType: bd create returned empty stdout")
		return "", fmt.Errorf("bd create returned no issue ID")
	}
	tracef("createBeadOfType: created bead %s; adding %d comments", id, numComments)

	for i := 0; i < numComments; i++ {
		text := fakeComment()
		if err := addComment(bd, dir, id, text); err != nil {
			tracef("createBeadOfType: addComment %d/%d for %s failed: %v", i+1, numComments, id, err)
			return "", fmt.Errorf("adding comment %d/%d: %w", i+1, numComments, err)
		}
	}
	tracef("createBeadOfType: finished comments for %s", id)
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
	args := []string{"dep", "add", issueID, dependsOnID, "--type", depType}
	tracef("addDep: dir=%s cmd=%s %s", dir, bd, strings.Join(args, " "))
	cmd := exec.Command(bd, args...)
	cmd.Dir = dir
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		tracef("addDep: failed: %v (issue=%s dependsOn=%s type=%s)", err, issueID, dependsOnID, depType)
		return err
	}
	return nil
}

func addComment(bd, dir, id, text string) error {
	tracef("addComment: dir=%s cmd=%s comment %s --stdin (text len=%d)", dir, bd, id, len(text))
	cmd := exec.Command(bd, "comment", id, "--stdin")
	cmd.Dir = dir
	cmd.Stdin = strings.NewReader(text)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		tracef("addComment: failed for %s: %v", id, err)
		return err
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
