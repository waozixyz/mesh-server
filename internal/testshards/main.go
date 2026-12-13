package main

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

var testName = regexp.MustCompile(`^(Test|Example|Fuzz)[A-Za-z0-9_]*$`)

var buildFlags = []string{"-tags", "-race", "-gcflags", "-ldflags", "-trimpath", "-mod", "-p", "-vet", "-a", "-x", "-work", "-buildvcs"}

var ownedFlags = []string{"-run", "-list", "-json", "-c", "-o", "-coverprofile", "-cover", "-covermode", "-coverpkg"}

type options struct {
	workers   int
	batch     int
	split     string
	binary    string
	testFlags []string
	packages  []string
}

type batch struct {
	names    []string
	output   bytes.Buffer
	err      error
	duration time.Duration
}

func main() {
	var settings options
	flag.IntVar(&settings.workers, "shards", 4, "number of concurrent test processes for the split package")
	flag.IntVar(&settings.batch, "batch", 3, "tests per process of the split package")
	flag.StringVar(&settings.split, "split", "", "package whose tests are divided between the processes")
	flag.StringVar(&settings.binary, "binary", "build/testshards/split.test", "where the split package's test binary is written")
	testFlags := flag.String("flags", "", "go test flags in the -name=value form, separated by spaces")
	flag.Parse()
	settings.testFlags = strings.Fields(*testFlags)
	settings.packages = flag.Args()
	err := runAll(settings)
	if err != nil {
		fmt.Fprintln(os.Stderr, "testshards:", err)
		os.Exit(1)
	}
}

func runAll(settings options) error {
	if settings.workers < 2 {
		return errors.New("use at least 2 shards, or plain go test")
	}
	if settings.batch < 1 {
		return errors.New("use at least 1 test per process")
	}
	if settings.split == "" {
		return errors.New("name the package to split with -split")
	}
	compileFlags, runFlags, err := separateFlags(settings.testFlags)
	if err != nil {
		return err
	}
	resolved, err := goLines(append([]string{"list"}, settings.packages...)...)
	if err != nil {
		return err
	}
	splitPath, err := onePackage(settings.split, "{{.ImportPath}}")
	if err != nil {
		return err
	}
	splitDirectory, err := onePackage(settings.split, "{{.Dir}}")
	if err != nil {
		return err
	}
	others, found := withoutPackage(resolved, splitPath)
	if !found {
		return fmt.Errorf("package %s is not in the test packages", settings.split)
	}
	binary, err := filepath.Abs(settings.binary)
	if err != nil {
		return err
	}
	err = os.MkdirAll(filepath.Dir(binary), 0o755)
	if err != nil {
		return err
	}
	started := time.Now()
	compileArgs := append(append([]string{"test", "-c", "-o", binary}, compileFlags...), settings.split)
	compiled := goCommand(compileArgs...)
	compiled.Stdout = os.Stdout
	compiled.Stderr = os.Stderr
	err = compiled.Run()
	if err != nil {
		return fmt.Errorf("compile the tests of %s: %w", settings.split, err)
	}
	names, err := listTests(binary, splitDirectory)
	if err != nil {
		return err
	}
	fmt.Printf("== compiled %s with %d tests in %.1fs\n", splitPath, len(names), time.Since(started).Seconds())
	otherResult := make(chan error, 1)
	go func() {
		otherResult <- runOthers(settings.testFlags, others)
	}()
	failed := runBatches(binary, splitDirectory, runFlags, divide(names, settings.batch), settings.workers)
	otherErr := <-otherResult
	fmt.Printf("== %s finished in %.1fs\n", splitPath, time.Since(started).Seconds())
	if failed > 0 {
		return fmt.Errorf("%d test processes of %s failed", failed, splitPath)
	}
	return otherErr
}

func separateFlags(testFlags []string) ([]string, []string, error) {
	var compileFlags []string
	var runFlags []string
	for _, value := range testFlags {
		name, _, _ := strings.Cut(value, "=")
		if !strings.HasPrefix(name, "-") || strings.HasPrefix(name, "--") {
			return nil, nil, fmt.Errorf("go test flag %q must use the -name=value form", value)
		}
		if contains(ownedFlags, name) {
			return nil, nil, fmt.Errorf("%s cannot be combined with sharded tests", name)
		}
		if contains(buildFlags, name) {
			compileFlags = append(compileFlags, value)
			continue
		}
		runFlags = append(runFlags, "-test."+strings.TrimPrefix(value, "-"))
	}
	return compileFlags, runFlags, nil
}

func contains(values []string, wanted string) bool {
	for _, value := range values {
		if value == wanted {
			return true
		}
	}
	return false
}

func goCommand(args ...string) *exec.Cmd {
	return exec.CommandContext(context.Background(), "go", args...)
}

func goLines(args ...string) ([]string, error) {
	command := goCommand(args...)
	command.Stderr = os.Stderr
	output, err := command.Output()
	if err != nil {
		return nil, fmt.Errorf("go %s: %w", strings.Join(args, " "), err)
	}
	return strings.Fields(string(output)), nil
}

func onePackage(pattern string, format string) (string, error) {
	lines, err := goLines("list", "-f", format, pattern)
	if err != nil {
		return "", err
	}
	if len(lines) != 1 {
		return "", fmt.Errorf("%s must name exactly one package", pattern)
	}
	return lines[0], nil
}

func withoutPackage(packages []string, split string) ([]string, bool) {
	var others []string
	found := false
	for _, name := range packages {
		if name == split {
			found = true
			continue
		}
		others = append(others, name)
	}
	return others, found
}

func listTests(binary string, directory string) ([]string, error) {
	command := exec.CommandContext(context.Background(), binary, "-test.list=.")
	command.Dir = directory
	command.Stderr = os.Stderr
	output, err := command.Output()
	if err != nil {
		return nil, fmt.Errorf("list the tests of %s: %w", binary, err)
	}
	var names []string
	for _, line := range strings.Split(string(output), "\n") {
		if testName.MatchString(line) {
			names = append(names, line)
		}
	}
	if len(names) == 0 {
		return nil, fmt.Errorf("%s has no tests to run", binary)
	}
	sort.Strings(names)
	return names, nil
}

func divide(names []string, size int) []*batch {
	var batches []*batch
	for start := 0; start < len(names); start += size {
		end := min(start+size, len(names))
		batches = append(batches, &batch{names: names[start:end]})
	}
	return batches
}

func runOthers(testFlags []string, packages []string) error {
	if len(packages) == 0 {
		return nil
	}
	args := append(append([]string{"test"}, testFlags...), packages...)
	command := goCommand(args...)
	var output bytes.Buffer
	command.Stdout = &output
	command.Stderr = &output
	err := command.Run()
	fmt.Print(output.String())
	if err != nil {
		return fmt.Errorf("other packages: %w", err)
	}
	return nil
}

func runBatches(binary string, directory string, runFlags []string, batches []*batch, workers int) int {
	queue := make(chan *batch)
	var printing sync.Mutex
	var group sync.WaitGroup
	failed := 0
	for range workers {
		group.Add(1)
		go func() {
			defer group.Done()
			for item := range queue {
				runBatch(binary, directory, runFlags, item)
				printing.Lock()
				if item.err != nil {
					failed++
					fmt.Printf("== FAILED %s: %v after %.1fs\n", strings.Join(item.names, " "), item.err, item.duration.Seconds())
				}
				fmt.Print(item.output.String())
				printing.Unlock()
			}
		}()
	}
	for _, item := range batches {
		queue <- item
	}
	close(queue)
	group.Wait()
	return failed
}

func runBatch(binary string, directory string, runFlags []string, item *batch) {
	started := time.Now()
	pattern := "-test.run=^(" + strings.Join(item.names, "|") + ")$"
	args := append(append([]string{}, runFlags...), pattern)
	command := exec.CommandContext(context.Background(), binary, args...)
	command.Dir = directory
	command.Stdout = &item.output
	command.Stderr = &item.output
	item.err = command.Run()
	item.duration = time.Since(started)
}
