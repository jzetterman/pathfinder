// Command pf sets up coding agents. So far it adds its hooks, instructions and skills, takes them back, runs the
// hooks, picks the models for delegated work, and changes the settings.
package main

import (
	"bufio"
	"cmp"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime/debug"
	"slices"
	"strings"
	"time"

	"golang.org/x/term"

	"github.com/jzetterman/pathfinder/internal/config"
	"github.com/jzetterman/pathfinder/internal/edit"
	"github.com/jzetterman/pathfinder/internal/hook"
	"github.com/jzetterman/pathfinder/internal/models"
	"github.com/jzetterman/pathfinder/internal/release"
	"github.com/jzetterman/pathfinder/internal/setup"
)

const usage = `usage: pf COMMAND

  install                choose what pf sets up, see the plan, and do it. Without options it asks. To choose without questions:
      --harness LIST     antigravity,claude,codex,grok,hermes,pi; auto is each one that pf finds
      --skill LIST       turn these on; all is every skill
      --no-skill LIST    turn these off
      --t3               also in T3 Code: for Antigravity, which has a folder of its own there, and an entry for the
                         Claude Code and the Codex of each added profile; --no-t3 takes that out
      --guard NAME=VALUE such as root=pkexec,signing=on
      --model JOB=MODEL  such as review="codex/sol high"; with commas, several models review
      --name NAME        yours, for agents to read; also --timezone and --style, which is how they should write
      --set KEY=VALUE    any other setting; see pf config get
  configure [PART]       change one part of that: harnesses, skills, guard, instructions, models or t3. Without a part,
                         it asks for one. It also takes the options of install
  profile                a second account of Claude Code, Codex or Grok, with folders of its own such as ~/.claude-work
      list               show the profiles, and where each agent lives
      add NAME           make one. It takes the options of install, for what differs from your other settings
      remove NAME        take pf's parts out of it. Your sign-in and sessions stay
  claude, codex, grok    start that agent, such as pf claude work. The word after it can be a profile; without one it is the
                         default. All other words go to the agent. Keys in the variables of your shell stay behind
  apply                  add pf's hooks, instructions and skills to each harness
      --overwrite PART   only put back a part that you changed, such as claude/stop
  rollback               undo the last apply
      --forget           give up on a file that it cannot change
  uninstall              take out all that pf added
  upgrade                get the newest release of pf, and apply it. pf rollback brings the old one back
      --check            only say whether there is one
  models                 pick the newest models again, and show them
  instructions           show the text that pf adds to what your agents read
  config get [KEY]       show one setting, or all of them
  config set KEY VALUE   change one setting; a list takes commas
  config add KEY VALUE   put one more in a list, such as models.review "claude/opus high"
  config remove KEY VALUE
                         take one out of a list
      --project          with reviews.start, get or set it for the project in this folder
  version                show which pf this is
  hook NAME              what the harnesses call; not for people

install, configure, profile, apply, rollback, uninstall and upgrade show their plan and ask first. They also take:
  --dry-run              only show the plan
  --yes                  do not ask

configure, config, models and instructions take --profile NAME, for the settings of one profile. install, configure,
profile add and apply take --existing, to let a profile use a folder that was there before it.
`

// short is what a person sees who types only pf.
const short = `pf sets up your coding agents: hooks, instructions, skills and models.

  pf install      choose what to set up, see the plan, and do it
  pf configure    change one part of it later
  pf upgrade      get the newest version
  pf rollback     undo the last change
  pf uninstall    take out all that pf added

Each of them shows its plan and asks before it changes anything. All commands and options: pf help
`

const seeHelp = ". To see what there is: pf help"

// script is the line that installs pf on a machine that does not have it.
const script = "curl -fsSL https://github.com/jzetterman/pathfinder/releases/latest/download/install.sh | sh -s --"

// configure is the command that changes one part of the settings.
const configure = "configure"

var lockLimit = 5 * time.Second

// version is that of the release. bin/release fills it in, since GitHub makes the tag only after
// the build.
var version string

// versionText tells which pf this is: the release, or the commit of a build from source.
func versionText() string {
	if version != "" {
		return "pf " + version
	}
	commit := "an unknown commit"
	if info, ok := debug.ReadBuildInfo(); ok {
		for _, s := range info.Settings {
			if s.Key == "vcs.revision" {
				commit = s.Value[:min(12, len(s.Value))]
			}
		}
	}
	return "pf (built from source at " + commit + ")"
}

func main() {
	args := os.Args[1:]
	if len(args) > 1 && args[0] == "hook" {
		result := hook.Run(args[1], args[2:], os.Stdin)
		io.WriteString(os.Stdout, result.Stdout)
		if result.Stderr != "" {
			fmt.Fprintln(os.Stderr, result.Stderr)
		}
		os.Exit(result.Exit)
	}
	home, err := os.UserHomeDir()
	if err == nil {
		in := os.Stdin
		if len(args) > 0 && args[0] == "install" && !term.IsTerminal(int(in.Fd())) && term.IsTerminal(int(os.Stdout.Fd())) {
			if tty, err := os.Open("/dev/tty"); err == nil { // in "curl ... | sh", the script is on standard input
				in = tty
			}
		}
		c := cli{home, in, os.Stdout, os.Stderr, term.IsTerminal(int(in.Fd())) && term.IsTerminal(int(os.Stdout.Fd()))}
		if harness, profile, ok := setup.Linked(home, os.Args[0]); ok {
			err = c.launchT3(harness, profile, args)
		} else if err = c.handOver(args); err == nil {
			err = c.run(args)
		}
	}
	if err != nil {
		if err != errToldAlready {
			fmt.Fprintln(os.Stderr, "pf: "+err.Error())
		}
		os.Exit(1) // never 2: a harness reads that as "deny"
	}
}

// cli runs the commands for people.
type cli struct {
	home     string
	in       io.Reader
	out, log io.Writer
	terminal bool // a person can answer
}

func (c cli) run(args []string) error {
	command := strings.Join(args[:min(1, len(args))], "")
	changes := slices.Contains([]string{"install", configure, "profile", setup.Apply, setup.Rollback, setup.Uninstall}, command)
	if open, _ := setup.Cut(c.home); open != "" && !changes {
		fmt.Fprintln(c.log, "pf: "+setup.Ways(open)+".")
	}
	profile := ""
	if slices.Contains([]string{configure, "config", "models", "instructions"}, command) {
		var err error
		if args, profile, err = c.takeProfile(args); err != nil {
			return err
		}
	}
	if at := slices.Index(args, "--project"); command == "config" && at > 0 {
		return c.project(profile, slices.Delete(args, at, at+1)[1:])
	}
	switch {
	case len(args) == 0:
		fmt.Fprint(c.out, short)
		return nil
	case command == "help" || command == "-h" || command == "--help":
		fmt.Fprint(c.out, usage)
		return nil
	case command == "version" || command == "--version":
		fmt.Fprintln(c.out, versionText())
		return nil
	case slices.Contains(config.ProfileHarnesses, command):
		return c.launch(command, args[1:])
	case command == "upgrade":
		return c.upgrade(args[1:])
	case command == "install" || command == configure:
		return c.install(command, profile, args[1:])
	case command == "profile":
		return c.profile(args[1:])
	case changes:
		return c.change(command, args[1:])
	case command == "models" && len(args) == 1:
		unlock, err := edit.Lock(c.home, lockLimit)
		if err != nil {
			return err
		}
		defer unlock()
		picks, err := c.models(profile)
		if err != nil {
			return err
		}
		for i, pick := range picks {
			if len(picks) > 1 {
				fmt.Fprintf(c.out, "%sProfile %s\n\n", strings.Repeat("\n", min(i, 1)), pick.cfg.Name())
			}
			fmt.Fprint(c.out, pick.Report)
		}
		return nil
	case command == "instructions" && len(args) == 1:
		cfg, broken := config.LoadProfile(c.home, cmp.Or(profile, config.DefaultProfile))
		text, err := setup.Instructions(c.home, cfg)
		if err != nil {
			return err
		}
		fmt.Fprintln(c.out, text)
		if !cfg.Instructions.Enabled {
			fmt.Fprintln(c.log, "pf: this text is turned off. To add it: pf config set instructions.enabled on, and then pf apply.")
		}
		return broken
	case command == "config" && len(args) > 1 && args[1] == "get" && len(args) < 4:
		cfg, broken := c.load(profile, nil) // still the settings that the hooks use
		if len(args) == 2 {
			fmt.Fprint(c.out, cfg)
			return broken
		}
		text, err := cfg.Get(args[2])
		fmt.Fprint(c.out, text)
		return errors.Join(err, broken)
	case command == "config" && len(args) > 3 && slices.Contains([]string{"set", "add", "remove"}, args[1]):
		if len(args) > 4 && !strings.HasPrefix(args[2], "models.") { // a model and its effort are two words
			break
		}
		return c.set(profile, args[1], args[2], strings.Join(args[3:], " "))
	}
	return fmt.Errorf("I do not know `%s`%s", "pf "+strings.Join(args, " "), seeHelp)
}

// project shows or changes a setting for the project in this folder.
func (c cli) project(profile string, args []string) error {
	folder, err := os.Getwd()
	if err != nil {
		return err
	}
	if len(args) < 2 || args[1] != config.StartKey || !(args[0] == "get" && len(args) == 2 || args[0] == "set" && len(args) == 3) {
		return fmt.Errorf("use `pf config get --project %s` or `pf config set --project %[1]s always`. Only that setting can differ for a project", config.StartKey)
	}
	paths := hook.Project(folder)
	repo := len(paths) > 0
	if !repo {
		if real, err := filepath.EvalSymlinks(folder); err == nil { // as Git does
			folder = real
		}
		paths = []string{folder}
	}
	if args[0] == "set" {
		real := c
		if home, err := filepath.EvalSymlinks(c.home); err == nil { // Git gives real paths
			real.home = home
		}
		name := real.short(paths[0])
		if !repo && (args[2] == string(config.StartAsk) || args[2] == string(config.StartAlways)) {
			return fmt.Errorf("this folder is in no Git repo, so it is no project. For all projects in it: pf config add reviews.%s-in %s", args[2], name)
		}
		if err := c.set(profile, name, args[1], args[2]); err != nil {
			return err
		}
		fmt.Fprintf(c.out, "%s is %s in %s, also in its worktrees.\n", args[1], args[2], name)
		all, _ := config.All(c.home, nil) // a profile can have lists of its own, and then it does not see this
		for _, cfg := range all {
			if now := cfg.Reviews.In(c.home, paths...); string(now) != args[2] && (profile == "" || profile == cfg.Name()) {
				fmt.Fprintf(c.out, "In the profile %s it is still %s, since that has projects of its own. To change it there: pf config set --profile %[1]s --project %[3]s %[4]s\n",
					cfg.Name(), now, args[1], args[2])
			}
		}
		return nil
	}
	cfg, broken := config.LoadProfile(c.home, cmp.Or(profile, config.DefaultProfile)) // as the agents of that profile have it
	fmt.Fprintln(c.out, cfg.Reviews.In(c.home, paths...))
	return broken
}

// set changes one setting. how is set, add or remove, or the folder of a project in which reviews.start gets the value.
func (c cli) set(profile, how, key, value string) error {
	unlock, err := edit.Lock(c.home, lockLimit)
	if err != nil {
		return err
	}
	defer unlock()
	file, err := c.saving(profile)
	if err != nil {
		return err
	}
	before := c.instructions()
	if how == "set" {
		file.after, err = config.Set(file.before, key, value)
	} else {
		now, broken := c.load(profile, nil)
		if broken != nil { // the list that counts is not the one in the file then
			return broken
		}
		switch how {
		case "add":
			file.after, err = config.Add(file.before, now, key, value)
		case "remove":
			file.after, err = config.Remove(file.before, now, key, value)
		default:
			file.after, err = config.SetIn(file.before, now, c.home, how, value, profile != "")
		}
	}
	if err != nil {
		return err
	}
	unsaved := map[string]string{file.path: file.after}
	if _, err := c.load(profile, nil); err == nil { // a mistake that was there already does not stop another setting
		if _, err := c.load(profile, unsaved); err != nil {
			return err
		}
	}
	if err := edit.Write(file.target, file.after); err != nil {
		return err
	}
	switch {
	case !setup.Applied(c.home):
	case strings.HasPrefix(key, "skills."):
		fmt.Fprintln(c.out, "Run `pf apply` to add skills, or take them out, by this setting.")
	case key == "harnesses":
		fmt.Fprintln(c.out, "Run `pf apply` to set up these harnesses, and to clean up the others.")
	case key == "profiles":
		fmt.Fprintln(c.out, "Run `pf apply` to set up these profiles, and to clean up the others.")
	case !slices.Equal(c.instructions(), before):
		fmt.Fprintln(c.out, "The text that your agents read changes with this. Run `pf apply` to update it.")
	}
	if cfg, err := c.load(profile, nil); err == nil && key == config.StartKey && value == string(config.StartAlways) && cfg.Models.Review.String() == config.NoModel {
		fmt.Fprintln(c.out, "models.review is none, so no agent starts a review. To let pf pick a model for it: pf config set models.review auto")
	}
	mine := strings.HasPrefix(key, "models.")
	if mine || (key == "guard.banned-models" || key == "harnesses") && models.Picked(c.home, "") {
		picks, err := c.models(profile)
		if err != nil {
			return fmt.Errorf("the setting is saved, but pf did not pick the models: %w", err)
		}
		fmt.Fprint(c.out, picks.lines(func(r *models.Report) bool { return mine || r.Changed }))
	}
	return nil
}

// instructions gives the text that the agents of each profile should read by the settings, or "" for none.
func (c cli) instructions() (texts []string) {
	all, _ := config.All(c.home, nil)
	for _, cfg := range all {
		text, err := setup.Instructions(c.home, cfg)
		if err != nil || !cfg.Instructions.Enabled {
			text = ""
		}
		texts = append(texts, text)
	}
	return texts
}

// pick has the models of one profile.
type pick struct {
	*models.Report
	cfg config.Config
}

type picks []pick

// lines shows the models of each profile for which show says so.
func (all picks) lines(show func(*models.Report) bool) string {
	var b strings.Builder
	for _, p := range all {
		if !show(p.Report) {
			continue
		}
		if len(all) > 1 {
			fmt.Fprintf(&b, "%sProfile %s\n", strings.Repeat("\n", min(b.Len(), 1)), p.cfg.Name())
		}
		b.WriteString(p.Lines())
	}
	return b.String()
}

// preview picks the models of each profile, and saves nothing.
func (c cli) preview(cfgs []config.Config) (all picks) {
	for _, cfg := range cfgs {
		all = append(all, pick{models.Preview(c.home, cfg), cfg})
	}
	return all
}

// save writes the picks down, and removes those of a profile that is gone. The caller holds the lock.
func (c cli) save(all picks) error {
	for _, p := range all {
		if err := p.Save(c.home); err != nil {
			return err
		}
	}
	shared, err := config.Load(c.home)
	if err == nil {
		models.Drop(c.home, shared.Profiles)
	}
	return nil
}

// models picks the models of one profile, or with "" of each. The caller holds the lock. Half the settings could move a job to
// another account, so a mistake in them stops it.
func (c cli) models(profile string) (picks, error) {
	all, err := config.All(c.home, nil)
	if err != nil {
		return nil, err
	}
	if profile != "" {
		all = slices.DeleteFunc(all, func(cfg config.Config) bool { return cfg.Name() != profile })
	}
	picks := c.preview(all)
	return picks, c.save(picks)
}

// change reads the options of apply, rollback or uninstall, and does it.
func (c cli) change(command string, args []string) error {
	run := request{command: command}
	flags := flag.NewFlagSet(command, flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	flags.BoolVar(&run.preview, "dry-run", false, "")
	flags.BoolVar(&run.yes, "yes", false, "")
	switch command {
	case setup.Apply:
		flags.StringVar(&run.only, "overwrite", "", "")
		flags.BoolVar(&run.adopt, "existing", false, "")
		flags.BoolVar(&run.program, "program", false, "") // for `pf upgrade`; not in the usage
	case setup.Rollback:
		flags.BoolVar(&run.forget, "forget", false, "")
	}
	if err := flags.Parse(args); err != nil || flags.NArg() > 0 {
		return errors.New("I do not know those options" + seeHelp)
	}
	if run.only != "" && run.program {
		return errors.New("--overwrite and --program do not go together")
	}
	all, _ := config.All(c.home, nil) // do reports a mistake in them
	if parts := setup.Parts(c.home, all...); run.only != "" && !slices.Contains(parts, run.only) {
		return fmt.Errorf("there is no part %q. The parts are: %s", run.only, strings.Join(parts, ", "))
	}
	return c.do(run)
}

// request is one run of a command that changes files.
type request struct {
	command              string
	preview, yes, forget bool
	only                 string // the one part to put back
	program              bool   // this pf also takes the place of the one that is there

	adopt   bool   // a profile can use a folder that was there before it
	profile string // the only one for which adopt counts, or "" for each

	// For a run that also changes settings.
	saves bool
	files []saving
	must  bool   // stop when a folder of a profile needs a yes that nobody gives
	back  bool   // a person can go back to the wizard
	again string // the command that makes the same choices
	then  string // what a person can do next
}

// saving is a settings file, as it was and as it will be.
type saving struct {
	profile       string // "" is the file for every profile
	path, target  string // target is the real file, behind any link
	there         bool
	before, after string
}

// saving reads a settings file.
func (c cli) saving(profile string) (file saving, err error) {
	file = saving{profile: profile, path: config.Path(c.home)}
	if profile != "" {
		file.path = config.ProfilePath(c.home, profile)
	}
	file.before, file.target, file.there, err = edit.Read(file.path)
	file.after = file.before
	if _, shared, _, _ := edit.Read(config.Path(c.home)); err == nil && profile != "" && file.target == shared {
		err = fmt.Errorf("%s leads to the settings that every profile shares. Remove that link, since the file is for what differs in one profile", c.short(file.path))
	}
	return file, err
}

// watch adds the settings files that a run does not change, so that its plan and its last check cover each of them.
func (c cli) watch(run *request) error {
	shared, _ := c.load("", run.unsaved()) // the plan reports a mistake in it
	for _, name := range append([]string{"", config.DefaultProfile}, shared.Profiles...) {
		if slices.ContainsFunc(run.files, func(file saving) bool { return file.profile == name }) {
			continue
		}
		file, err := c.saving(name)
		if err != nil {
			return err
		}
		run.files = append(run.files, file)
	}
	for i, file := range run.files {
		for _, other := range run.files[:i] {
			if file.target == other.target && (file.before != file.after || other.before != other.after) {
				return fmt.Errorf("%s and %s are one file, through a link. Each profile needs its own", c.short(other.path), c.short(file.path))
			}
		}
	}
	return nil
}

// changed gives the settings files that the run saves.
func (run request) changed() (files []setup.SettingsFile) {
	for _, file := range run.files {
		if file.before == file.after {
			continue
		}
		one := setup.SettingsFile{Path: file.path, Target: file.target, After: &file.after}
		if file.there {
			one.Before = &file.before
		}
		files = append(files, one)
	}
	return files
}

// unsaved gives the texts of the settings files after the run, also of those that stay as they were. So the plan is about
// what pf has read, and not about a later change.
func (run request) unsaved() map[string]string {
	texts := map[string]string{}
	for _, file := range run.files {
		texts[file.path] = file.after
	}
	return texts
}

// load reads the settings of a profile, or with "" those that every profile shares.
func (c cli) load(profile string, unsaved map[string]string) (config.Config, error) {
	if profile != "" {
		return config.ReadProfile(c.home, profile, unsaved)
	}
	if text, ok := unsaved[config.Path(c.home)]; ok {
		return config.Parse(text)
	}
	return config.Load(c.home)
}

const noAgent = `pf found no coding agent on this computer. It works with Antigravity, Claude Code, Codex, Grok, Hermes and Pi.
Install one of them, and then run: pf install
`

// agents reports whether there is a coding agent that pf can set up: one that is here, or one that these settings name.
func (c cli) agents(cfg config.Config) bool {
	return slices.ContainsFunc(setup.Places(c.home, cfg), func(p setup.Place) bool { return p.Found || p.Chosen })
}

// remains says what is still here after an uninstall, and how to delete it. A program that hooks still call has to stay.
func (c cli) remains(called bool) (text string) {
	if !called && setup.Ready(c.home) == nil {
		text = "The program itself is still here. To delete it: rm " + setup.Program + "\n"
	}
	folder := filepath.Dir(config.Path(c.home))
	if there, _ := os.ReadDir(folder); len(there) > 0 {
		text += "Your settings and your own skills are still in " + c.short(folder) + ". pf leaves that folder to you.\n"
	}
	return text
}

var errBack = errors.New("the user wants to go back")

// do shows what a run would change, asks, and does it.
func (c cli) do(run request) error {
	command, only, forget := run.command, run.only, run.forget
	open, err := setup.Cut(c.home)
	if err != nil {
		return err
	}
	if open != "" && (only != "" || run.saves || run.program || command != open && command != setup.Rollback) {
		return errors.New(setup.Ways(open))
	}
	build := func() (*setup.Job, error) {
		switch {
		case command == setup.Rollback:
			return setup.Undo(c.home)
		case open != "":
			return setup.Resume(c.home)
		case command == setup.Uninstall:
			return setup.Remove(c.home)
		}
		all, err := config.All(c.home, run.unsaved())
		if err != nil {
			return nil, err // a plan from half the settings would mislead
		}
		for i := range all {
			all[i].Adopt = run.adopt && (run.profile == "" || run.profile == all[i].Name())
		}
		plan := func() (*setup.Job, error) { return setup.Plan(c.home, all[0], only, all[1:]...) }
		if !run.program {
			return plan()
		}
		if !setup.Applied(c.home) { // a person who did not want the setup gets only the program
			plan = func() (*setup.Job, error) { return setup.Nothing(c.home) }
		}
		self, err := os.Executable()
		if err != nil {
			return nil, err
		}
		if have, err := setup.Version(c.home); err != nil {
			return nil, err
		} else if release.Newer(have, version) { // two upgrades at the same time
			return nil, fmt.Errorf("pf %s is there by now, and it is newer than %s", have, version)
		}
		job, err := plan()
		if err == nil {
			err = job.Upgrade(self)
		}
		return job, err
	}
	if run.program {
		if err := setup.Ready(c.home); err != nil {
			return err
		}
	}
	if run.saves {
		if err := c.watch(&run); err != nil {
			return err
		}
	}
	job, err := build()
	if err != nil {
		return err
	}
	if job == nil {
		fmt.Fprintln(c.out, "There is no run to undo.")
		return nil
	}
	in := bufio.NewReader(c.in)
	yes := func(question string) (bool, string) {
		fmt.Fprint(c.out, question)
		answer, _ := in.ReadString('\n')
		answer = strings.ToLower(strings.TrimSpace(answer))
		return answer == "y" || answer == "yes", answer
	}
	waiting := slices.DeleteFunc(slices.Clone(job.Waiting), func(f setup.Folder) bool { return run.profile != "" && f.Profile != run.profile })
	if len(waiting) > 0 && run.saves && !run.preview {
		var folders []string
		for _, folder := range waiting {
			folders = append(folders, fmt.Sprintf("  %s, for the profile %s\n", c.short(folder.Path), folder.Profile))
		}
		there := "This was there before the profile, and pf did not make it:\n" + strings.Join(folders, "")
		if len(folders) > 1 {
			there = "These were there before the profile, and pf did not make them:\n" + strings.Join(folders, "")
		}
		switch {
		case !run.yes && c.terminal:
			fmt.Fprint(c.out, there+"With yes, pf adds its parts there, as it does in your usual folders. Your sign-in and all your own files stay.\n")
			if run.adopt, _ = yes("Use it? [y/N] "); run.adopt {
				if job, err = build(); err != nil {
					return err
				}
			} else if run.must {
				fmt.Fprintln(c.out, "Nothing changed.")
				return nil
			}
			fmt.Fprintln(c.out)
		case run.must:
			return errors.New("nothing changed. " + there + "To let the profile use it, add --existing")
		}
	}
	switch {
	case open == command:
		fmt.Fprintf(c.out, "The last %s is not finished. This finishes it:\n\n", open)
	case open != "":
		fmt.Fprintf(c.out, "The last %s is not finished. This undoes it:\n\n", open)
	case command == setup.Rollback:
		fmt.Fprint(c.out, "This undoes the last run:\n\n")
	}
	empty := job.Text+job.Unchanged == ""
	if empty && only != "" {
		return fmt.Errorf("by your settings, pf does not add %s", only)
	}
	if empty && command == setup.Apply && open == "" {
		if !c.agents(config.Config{}) {
			fmt.Fprint(c.out, noAgent)
		} else {
			fmt.Fprintln(c.out, "Your settings name no agent that is here, so there is none to set up. To take each one that pf finds: pf config set harnesses auto")
		}
	}
	fmt.Fprint(c.out, job.Text)
	var picks picks // for an install
	every := func(*models.Report) bool { return true }
	if run.saves {
		all, _ := config.All(c.home, run.unsaved()) // the plan is made of them
		picks = c.preview(all)
		fmt.Fprint(c.out, c.settingsPlan(run))
		if !empty {
			fmt.Fprintf(c.out, "Models for work that an agent hands to another agent:\n\n%s\n", picks.lines(every))
		}
	}
	switch {
	case job.Clears && job.Skipped:
		fmt.Fprint(c.out, "The record of the last run goes too. After that, there is no rollback.\n\n")
	case job.Clears:
		fmt.Fprint(c.out, "pf's own records go too, with their copies of your files. After that, there is no rollback.\n\n")
	}
	approvals := job.Approvals()
	approvalPlan := approvals.Plan()
	fmt.Fprint(c.out, approvalPlan+job.Unchanged)
	idle := job.Changes == 0 && open == "" && command != setup.Rollback && !job.Clears && !approvals.Waits() &&
		!slices.ContainsFunc(run.files, func(f saving) bool { return f.before != f.after }) && !slices.ContainsFunc(picks, func(p pick) bool { return p.Stale || p.Changed })
	var ready, skipped error
	if job.Calls { // hooks that are there already call it too
		ready = setup.Ready(c.home)
	}
	if job.Skipped {
		skipped = errors.New("pf cannot change every file; see the reasons above")
	}
	switch {
	case run.preview:
		fmt.Fprintln(c.out, "This was a preview. Nothing changed.")
		return errors.Join(skipped, ready)
	case ready != nil:
		return fmt.Errorf("nothing changed. %w", ready)
	case idle:
		fmt.Fprintln(c.out, "There is nothing to do.")
		if run.saves { // an apply still saves the models that it finds
			if !empty {
				c.command(run)
			}
			return skipped
		}
	case !run.yes && !c.terminal:
		return errors.New("nothing changed. Without a terminal, pf needs --yes to go on")
	case !run.yes:
		question := "Go on? [y/N] "
		if run.back {
			question = "Go on? [y/N, or b to go back] "
		}
		ok, answer := yes(question)
		if run.back && (answer == "b" || answer == "back") {
			return errBack
		}
		if !ok {
			fmt.Fprintln(c.out, "Nothing changed.")
			return nil
		}
	}
	unlock, err := edit.Lock(c.home, lockLimit)
	if err != nil {
		return err
	}
	defer unlock()
	// Another pf or an app can have changed something since the plan.
	if now, err := setup.Cut(c.home); err != nil || now != open {
		return errors.Join(errors.New("another pf ran in the meantime, so nothing changed. Try again"), err)
	}
	if job.Calls {
		if err := setup.Ready(c.home); err != nil {
			return fmt.Errorf("nothing changed. %w", err)
		}
	}
	now, err := build()
	if err != nil {
		return err
	}
	if now == nil || !now.Same(job) {
		return errors.New("something changed since the plan, so pf did nothing. Try again")
	}
	if approvals = nil; !idle { // Codex can say something else by now, such as after an upgrade
		if approvals = now.Approvals(); approvals.Plan() != approvalPlan {
			return errors.New("something changed in Codex since the plan, so pf did nothing. Try again")
		}
	}
	if run.saves {
		all, _ := config.All(c.home, run.unsaved())
		if c.preview(all).lines(every) != picks.lines(every) {
			return errors.New("a harness has other models since the plan, so pf did nothing. Try again")
		}
		// This goes last, since the checks above ask the harnesses, and that takes time.
		for _, file := range run.files {
			now, err := c.saving(file.profile)
			if err != nil {
				return err
			}
			if now.before != file.before || now.target != file.target {
				return errors.New("your settings changed since the plan, so pf did nothing. Try again")
			}
		}
		now.Settings = run.changed()
	}
	now.Forget = forget
	first := !setup.Applied(c.home)
	if err := now.Do(); err != nil {
		return err
	}
	if left := approvals.Settle(); left != "" {
		fmt.Fprintln(c.log, left)
	}
	if run.saves {
		if err := c.save(picks); err != nil { // what the plan showed, also if a harness has a newer one by now
			fmt.Fprintf(c.log, "pf could not save the models: %v\nThen run `pf models`.\n", err)
		}
	} else if shared, err := config.Load(c.home); job.Profiles && err == nil && !setup.Applied(c.home) {
		models.Drop(c.home, shared.Profiles)
	} else if command == setup.Apply && (!now.Upgrades() || setup.Applied(c.home)) || job.Profiles && setup.Applied(c.home) {
		if picks, err := c.models(""); err != nil {
			fmt.Fprintf(c.log, "pf could not pick the models: %v\nThen run `pf models`.\n", err)
		} else if text := picks.lines(func(r *models.Report) bool { return r.Changed }); text != "" {
			fmt.Fprintf(c.out, "Models for work that an agent hands to another agent:\n\n%s\n", text)
		}
	}
	if now.GaveUp != nil {
		return fmt.Errorf("pf gave up on a file: %w", now.GaveUp)
	}
	switch {
	case job.Skipped && command == setup.Rollback && !forget:
		fmt.Fprintln(c.out, "pf keeps the record of what it skipped. Fix that and run `pf rollback` again, "+
			"or give up on it with `pf rollback --forget`.")
	case job.Skipped && !idle:
		fmt.Fprintln(c.out, "Done, except for what pf skipped.")
	case !idle:
		fmt.Fprintln(c.out, "Done.")
	}
	if cfg, err := config.Load(c.home); run.saves && job.Calls && first && setup.Applied(c.home) {
		fmt.Fprintln(c.out, "Start a new session of your agent, so that it reads all this.")
		if err == nil && cfg.Guard.ForcePush { // pf blocks it, and without pf it still pushes nothing
			fmt.Fprintln(c.out, "To see pf at work, ask your agent to run: git push --force --dry-run")
		}
	}
	if run.back && job.Recorded() { // if not, a rollback undoes an older run
		fmt.Fprintln(c.out, "To take this out of your agents again: pf rollback")
	}
	c.command(run)
	if now.More && !job.Skipped { // it was cut off, and had skipped a file before that
		return errors.New("a file that pf skipped earlier still has its hooks. Run `pf uninstall` again")
	}
	if command == setup.Uninstall && !job.Skipped {
		left := now.Left()
		if len(left) > 0 {
			fmt.Fprintf(c.out, "Some hooks still call pf. Take them out before you delete the program:\n  %s\n",
				strings.Join(left, "\n  "))
		}
		fmt.Fprint(c.out, c.remains(len(left) > 0))
	}
	return skipped
}
