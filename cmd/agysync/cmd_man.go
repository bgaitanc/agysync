package main

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/spf13/pflag"

	manpages "github.com/bgaitanc/agysync/docs/man"
	"github.com/bgaitanc/agysync/internal/i18n"
	"github.com/bgaitanc/agysync/internal/ui"
)

var (
	manIsInteractive = func(w io.Writer) bool {
		return ui.IsTerminal(w) && !strings.EqualFold(strings.TrimSpace(os.Getenv("TERM")), "dumb")
	}
	manTermWidth = ui.TerminalWidth
	manLookPath  = exec.LookPath
	manStat      = os.Stat
	manGOOS      = func() string { return runtime.GOOS }

	manRunSystemMan = func(manBin, filePath string, in io.Reader, out, errOut io.Writer) error {
		// Use exec.Command (not CommandContext) so interactive Ctrl+C in man/less
		// does not SIGKILL the pager and leave the terminal in a broken state.
		cmd := exec.Command(manBin, filePath)
		cmd.Stdin = in
		cmd.Stdout = out
		cmd.Stderr = errOut
		return cmd.Run()
	}

	manRunTextPager = func(bin string, pagerArgs []string, text string, out, errOut io.Writer) error {
		cmd := exec.Command(bin, pagerArgs...)
		cmd.Stdin = strings.NewReader(text)
		cmd.Stdout = out
		cmd.Stderr = errOut
		return cmd.Run()
	}
)

func cmdMan(opts globalOpts, args []string, in io.Reader, out, errOut io.Writer, tr *i18n.Translator, outStyle, errStyle *ui.Style) int {
	var raw *bool
	fs, _, tr, outStyle, errStyle, _, done, code := parseSubFlags("man", i18n.KeyManUsageHeader, opts, args, tr, out, errOut, outStyle, errStyle, func(fs *pflag.FlagSet, tr *i18n.Translator) {
		raw = fs.BoolP("raw", "r", false, tr.T(i18n.KeyManFlagRaw))
	})
	if done {
		return code
	}
	if len(fs.Args()) != 0 {
		fmt.Fprintln(errOut, errStyle.ErrorLine(tr.T(i18n.KeyCLIErrorPrefix, tr.T(i18n.KeyManArgsErr))))
		return 2
	}

	content := manpages.ForLocale(string(tr.Locale()))
	if *raw || !manIsInteractive(out) {
		fmt.Fprint(out, content)
		return 0
	}

	if manBin, err := manLookPath("man"); err == nil {
		return renderWithSystemMan(manBin, content, in, out, errOut, tr, errStyle)
	}

	return renderWithFallbackPager(content, out, errOut, outStyle)
}

func renderWithSystemMan(manBin, content string, in io.Reader, out, errOut io.Writer, tr *i18n.Translator, errStyle *ui.Style) int {
	tmpDir, err := os.MkdirTemp("", "agysync-man-*")
	if err != nil {
		fmt.Fprintln(errOut, errStyle.ErrorLine(tr.T(i18n.KeyManViewerErr, err)))
		return 1
	}
	defer os.RemoveAll(tmpDir)

	tmpFile := filepath.Join(tmpDir, "agysync.1")
	if err := os.WriteFile(tmpFile, []byte(content), 0o600); err != nil {
		fmt.Fprintln(errOut, errStyle.ErrorLine(tr.T(i18n.KeyManViewerErr, err)))
		return 1
	}

	if err := manRunSystemMan(manBin, tmpFile, in, out, errOut); err != nil {
		fmt.Fprintln(errOut, errStyle.ErrorLine(tr.T(i18n.KeyManViewerErr, err)))
		return 1
	}
	return 0
}

func renderWithFallbackPager(content string, out, errOut io.Writer, outStyle *ui.Style) int {
	width := manTermWidth(out)
	pagerBin, pagerArgs, allowANSI, hasPager := resolveFallbackPager()

	renderStyle := outStyle
	if hasPager && !allowANSI {
		renderStyle = ui.New(false)
	}
	formatted := renderRoff(content, width, renderStyle)

	if hasPager {
		if err := manRunTextPager(pagerBin, pagerArgs, formatted, out, errOut); err == nil {
			return 0
		}
		fmt.Fprint(out, renderRoff(content, width, outStyle))
		return 0
	}

	fmt.Fprint(out, formatted)
	return 0
}

func resolveFallbackPager() (bin string, pagerArgs []string, allowANSI bool, found bool) {
	if envPager := strings.TrimSpace(os.Getenv("PAGER")); envPager != "" {
		if parts := strings.Fields(envPager); len(parts) > 0 {
			candidate := parts[0]
			args := parts[1:]
			resolved := candidate
			ok := false
			if strings.ContainsAny(candidate, `/\`) {
				if info, err := manStat(candidate); err == nil && !info.IsDir() {
					ok = true
				}
			} else if p, err := manLookPath(candidate); err == nil {
				resolved = p
				ok = true
			}
			if ok {
				base := strings.TrimSuffix(strings.ToLower(filepath.Base(resolved)), ".exe")
				ansi := (base == "less" || slices.Contains(args, "-R")) && base != "more"
				return resolved, args, ansi, true
			}
		}
	}

	if lessBin, err := manLookPath("less"); err == nil {
		return lessBin, []string{"-R"}, true, true
	}

	if manGOOS() == "windows" {
		if gitBin, err := manLookPath("git"); err == nil {
			lessPath := filepath.Join(filepath.Dir(gitBin), "..", "usr", "bin", "less.exe")
			if info, statErr := manStat(lessPath); statErr == nil && !info.IsDir() {
				return lessPath, []string{"-R"}, true, true
			}
		}
	}

	if moreBin, err := manLookPath("more"); err == nil {
		return moreBin, nil, false, true
	}

	return "", nil, true, false
}
