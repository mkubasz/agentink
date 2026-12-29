// Package arch holds the import-boundary test of ADR 0001: a slice imports
// only its context's domain, the platform and the contracts; a domain imports
// only the platform and the contracts; the platform imports no context.
package arch_test

import (
	"context"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const sliceAskQuestion = "internal/inbox/askquestion"

const machineDaemon = "internal/daemon"

// inboxModule is the first context module of INK-53 (ADR 0052).
const inboxModule = "internal/inbox/module"

// Phase 2 transport modules (ADR 0052).
const (
	scoutModule  = "internal/scout/module"
	worldsModule = "internal/worlds/module"
	inkModule    = "internal/ink/module"
)

// agentsModule is the agents context module (INK-53 phase 2).
const agentsModule = "internal/agents/module"

// agentsDomain is the agents context's domain root; since INK-53 phase 3 it
// holds sub-packages only (activity, mission, observed, profiles, review, rex,
// runtime, telemetry, hookprovider).
const agentsDomain = "internal/agents/domain"

const sliceRelayBranch = "internal/hosts/relaybranch"

const sliceDispatch = "internal/agents/dispatchmission"

const module = "github.com/mkubasz/agentink/"

const (
	sliceCreateSandbox = "internal/sandboxes/createsandbox"
	sandboxesDomain    = "internal/sandboxes/domain"
)

func TestArch_SlicesImportOnlyDomainAndPlatform(t *testing.T) {
	t.Parallel()

	root := filepath.Join("..", "..")

	var violations []string

	err := filepath.WalkDir(filepath.Join(root, "internal"), func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}

		rel, _ := filepath.Rel(root, path)
		pkgDir := filepath.ToSlash(filepath.Dir(rel))

		for _, imp := range imports(t, path) {
			if !allowed(pkgDir, imp) {
				violations = append(violations, rel+" imports "+imp)
			}
		}

		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	if len(violations) > 0 {
		t.Fatalf("import boundary (ADR 0001) broken:\n  %s", strings.Join(violations, "\n  "))
	}
}

// allowed says whether a file in pkgDir (e.g. internal/inbox/askquestion)
// may import imp.
func allowed(pkgDir, imp string) bool {
	if !strings.HasPrefix(imp, module) {
		return true // standard library and third parties
	}

	target := strings.TrimPrefix(imp, module)
	parts := strings.Split(pkgDir, "/")

	// An internal/app/<topic> package (INK-53) is a leaf under the composition
	// root: it never imports internal/app or a sibling topic, so no cycle can
	// grow back into the root.
	if ok, decided := treeMayImport(parts, target); decided {
		return ok
	}

	if ok, restricted := restrictedMayImport(parts[1], pkgDir, target); restricted {
		return ok
	}

	// A context package: internal/<ctx>/<domain|slice>. The domain and its
	// sub-packages (assets such as templates and fonts) are shared inside the
	// context; slices never import each other.
	ctx := parts[1]
	domain := "internal/" + ctx + "/domain"

	if sharedTarget(target) {
		return true
	}

	// The context's module (ADR 0052) is its wiring: it may import the
	// context's own slices and domain, never another context.
	if len(parts) > 2 && parts[2] == "module" {
		return moduleMayImport(ctx, target)
	}

	if target == domain || strings.HasPrefix(target, domain+"/") {
		return pkgDir != domain || target != domain
	}

	return false
}

// appRoot is the composition root; its topic packages are leaves beneath it.
const appRoot = "internal/app"

// appTopicMayImport: a topic package imports neither the root nor a sibling.
func appTopicMayImport(target string) bool {
	return target != appRoot && !strings.HasPrefix(target, appRoot+"/")
}

// treeMayImport decides for the trees that are no context: the composition root
// (which wires everything, its topic packages being leaves), the arch tests and
// the platform. decided is false for a context's package.
func treeMayImport(parts []string, target string) (ok, decided bool) {
	switch parts[1] {
	case "app":
		return len(parts) == 2 || appTopicMayImport(target), true
	case "arch":
		return true, true
	case "platform":
		return sharedTarget(target), true
	}

	return false, false
}

// sharedTarget: the contracts and the platform are open to every package.
func sharedTarget(target string) bool {
	return target == "contracts" || strings.HasPrefix(target, "internal/platform/")
}

// daemonPackages is the daemon of a registered machine (ADR 0022) split by
// responsibility (INK-53 phase 7). Each package lists the sibling packages it
// may import; the table is a DAG: spool, ledger and projects are leaves, and
// the root package (internal/daemon) composes all of them.
var daemonPackages = map[string][]string{
	daemonSpool: {},
	"ledger":    {},
	"projects":  {},
	"questions": {daemonSpool},
	"missions":  {"ledger", "projects", daemonSpool},
	"branches":  {"ledger", "missions", "projects", daemonSpool},
}

const daemonSpool = "spool"

// daemonAgentsDomain are the only daemon packages that may use the hub's
// agents domain (ADR 0022: they compose launch requests and the wake prompt),
// and daemonAgentsPackages the only sub-packages of it they may use (INK-53
// phase 3: review, telemetry and the hook providers stay hub-only).
var daemonAgentsDomain = map[string]bool{
	machineDaemon:               true,
	machineDaemon + "/missions": true,
}

var daemonAgentsPackages = map[string]bool{
	agentsDomain + "/activity": true, agentsDomain + "/mission": true, agentsDomain + "/observed": true,
	agentsDomain + "/profiles": true, agentsDomain + "/rex": true, agentsDomain + "/runtime": true,
}

// daemonMayImport: a daemon package imports the platform and contracts freely,
// the agents domain only where daemonAgentsDomain names it, and sibling daemon
// packages only along daemonPackages. Nothing else of the hub.
func daemonMayImport(pkgDir, target string) bool {
	if sharedTarget(target) {
		return true
	}

	if strings.HasPrefix(target, agentsDomain) {
		return daemonAgentsDomain[pkgDir] && daemonAgentsPackages[target]
	}

	sub, ok := strings.CutPrefix(target, machineDaemon+"/")
	if !ok || strings.Contains(sub, "/") {
		return false
	}

	if _, known := daemonPackages[sub]; !known {
		return false
	}

	if pkgDir == machineDaemon {
		return true
	}

	self, _ := strings.CutPrefix(pkgDir, machineDaemon+"/")

	return slices.Contains(daemonPackages[self], sub)
}

// restrictedMayImport answers for the packages with their own import table (the
// machine daemon and agentink-cli); restricted is false for every other package.
func restrictedMayImport(name, pkgDir, target string) (ok, restricted bool) {
	if sharedTarget(target) {
		return false, false
	}

	switch name {
	case "daemon":
		return daemonMayImport(pkgDir, target), true
	case "cli":
		return cliMayImport(pkgDir, target), true
	}

	return false, false
}

const (
	cliRoot      = "internal/cli"
	cliQuestions = "questions"
	cliKit       = "clikit"
	cliCheck     = cliRoot + "/check"
	inboxDomain  = "internal/inbox/domain"
)

// cliPackages is agentink-cli (internal/cli, INK-53 follow-up) split by command
// group. Each package lists the sibling packages it may import; the table is a
// DAG: clikit is the leaf every package builds on, and the root package
// (internal/cli) composes all of them.
var cliPackages = map[string][]string{
	cliKit:       {},
	cliQuestions: {cliKit},
	"check":      {cliKit, cliQuestions},
	"hook":       {cliKit},
	"host":       {cliKit},
	"instance":   {cliKit},
	"mcp":        {cliKit},
	"mission":    {cliKit},
	"workspace":  {cliKit},
	"scout":      {cliKit, cliQuestions},
	"spec":       {cliKit, cliQuestions},
}

// cliHubImports are the only hub packages a CLI package may use besides the
// platform and the contracts (the CLI is a thin client of agentinkd, ADR 0007).
// The roots of these packages are listed with their sub-packages as prefixes.
var cliHubImports = map[string][]string{
	cliCheck:                     {"internal/specflow/domain/workflowkit"},
	"internal/cli/hook":          {agentsDomain + "/hookprovider", agentsDomain + "/observed"},
	"internal/cli/host":          {agentsDomain + "/profiles", agentsDomain + "/rex", machineDaemon},
	"internal/cli/instance":      {"internal/worlds/domain"},
	"internal/cli/spec":          {agentsDomain + "/observed", agentsDomain + "/telemetry", "internal/specflow/domain/workflowkit", "internal/specflow/syncskills", "internal/projects/domain"},
	cliRoot + "/" + cliQuestions: {inboxDomain},
}

// cliMayImport: a CLI package imports the platform and contracts freely,
// sibling CLI packages only along cliPackages, and the hub packages named in
// cliHubImports. Nothing else of the hub.
func cliMayImport(pkgDir, target string) bool {
	if sub, ok := strings.CutPrefix(target, cliRoot+"/"); ok {
		if _, known := cliPackages[sub]; !known || strings.Contains(sub, "/") {
			return false
		}

		if pkgDir == cliRoot {
			return true
		}

		self, _ := strings.CutPrefix(pkgDir, cliRoot+"/")

		return slices.Contains(cliPackages[self], sub)
	}

	for _, prefix := range cliHubImports[pkgDir] {
		if target == prefix || strings.HasPrefix(target, prefix+"/") {
			return true
		}
	}

	return false
}

// moduleMayImport: a context module imports its own context's packages (slices
// and domain), never another context and never itself.
func moduleMayImport(ctx, target string) bool {
	return strings.HasPrefix(target, "internal/"+ctx+"/") && target != "internal/"+ctx+"/module"
}

func imports(t *testing.T, path string) []string {
	t.Helper()

	f, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
	if err != nil {
		t.Fatal(err)
	}

	out := make([]string, 0, len(f.Imports))
	for _, imp := range f.Imports {
		out = append(out, strings.Trim(imp.Path.Value, `"`))
	}

	return out
}

// knowledgeDomain is the knowledge context's domain root; sub-packages are
// layered (docs/architecture/modular-hub.md): the root imports none of them,
// scope imports only the root, enrich also scope, report also enrich.
const knowledgeDomain = "internal/knowledge/domain"

var knowledgeDomainLayers = map[string][]string{
	knowledgeDomain:             {},
	knowledgeDomain + "/scope":  {knowledgeDomain},
	knowledgeDomain + "/enrich": {knowledgeDomain, knowledgeDomain + "/scope"},
	knowledgeDomain + "/report": {knowledgeDomain, knowledgeDomain + "/scope", knowledgeDomain + "/enrich"},
}

// checkDomainLayers fails when a package of a layered domain imports a sibling
// it may not (layers lists, for each package, the siblings it may import).
func checkDomainLayers(t *testing.T, domain string, layers map[string][]string, label string) {
	t.Helper()

	root := filepath.Join("..", "..")

	for pkg, may := range layers {
		entries, err := os.ReadDir(filepath.Join(root, filepath.FromSlash(pkg)))
		if err != nil {
			t.Fatal(err)
		}

		for _, e := range entries {
			if e.IsDir() || !strings.HasSuffix(e.Name(), ".go") || strings.HasSuffix(e.Name(), "_test.go") {
				continue
			}

			for _, imp := range imports(t, filepath.Join(root, filepath.FromSlash(pkg), e.Name())) {
				target := strings.TrimPrefix(imp, module)
				if !strings.HasPrefix(target, domain) || target == pkg || slices.Contains(may, target) {
					continue
				}

				t.Errorf("%s/%s imports %s: breaks the %s domain layering", pkg, e.Name(), target, label)
			}
		}
	}
}

func TestArch_KnowledgeDomainLayers(t *testing.T) {
	t.Parallel()

	checkDomainLayers(t, knowledgeDomain, knowledgeDomainLayers, "knowledge")
}

// stewardDomain is the steward context's domain root; its sub-packages are
// layered (docs/architecture/modular-hub.md): provider is the base, vault and
// cli sit on it (cli also on vault), factory on top. The root holds no code.
const stewardDomain = "internal/steward/domain"

var stewardDomainLayers = map[string][]string{
	stewardDomain + "/provider": {},
	stewardDomain + "/vault":    {stewardDomain + "/provider"},
	stewardDomain + "/cli":      {stewardDomain + "/provider", stewardDomain + "/vault"},
	stewardDomain + "/factory":  {stewardDomain + "/provider", stewardDomain + "/cli"},
}

func TestArch_StewardDomainLayers(t *testing.T) {
	t.Parallel()

	checkDomainLayers(t, stewardDomain, stewardDomainLayers, "steward")
}

func TestArch_AppTopicPackages(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		pkg, imp string
		ok       bool
	}{
		"app to everything":        {appRoot, module + sliceAskQuestion, true},
		"app to its topic package": {appRoot, module + "internal/app/workspace", true},
		"topic to a context":       {"internal/app/workspace", module + "internal/projects/domain", true},
		"topic to the root":        {appRoot + "/workspace", module + appRoot, false},
		"topic to a sibling topic": {"internal/app/workspace", module + "internal/app/resume", false},
	}

	for name, tc := range cases {
		if got := allowed(tc.pkg, tc.imp); got != tc.ok {
			t.Errorf("%s: allowed(%s, %s) = %v, want %v", name, tc.pkg, tc.imp, got, tc.ok)
		}
	}
}

func TestArch_SandboxesImports(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		pkg, imp string
		ok       bool
	}{
		// INK-50: drivers and state stores are adapters of the sandboxes
		// domain; only the composition root picks one, and conformance runs
		// on the ports alone.
		"sandbox slice to domain":    {sliceCreateSandbox, module + sandboxesDomain, true},
		"sandbox slice to a driver":  {sliceCreateSandbox, module + "internal/sandboxes/driver/fake", false},
		"sandbox slice to a store":   {sliceCreateSandbox, module + "internal/sandboxes/statestore/memory", false},
		"driver to sandboxes domain": {"internal/sandboxes/driver/fake", module + sandboxesDomain, true},
		"driver to scout domain":     {"internal/sandboxes/driver/fake", module + "internal/scout/domain", false},
		"store to a slice":           {"internal/sandboxes/statestore/memory", module + sliceCreateSandbox, false},
		"conformance to a driver":    {"internal/sandboxes/conformance", module + "internal/sandboxes/driver/fake", false},
		"conformance to contracts":   {"internal/sandboxes/conformance", module + "contracts", true},
		"scout to sandboxes domain":  {"internal/scout/domain", module + sandboxesDomain, false},
		"app to a sandbox driver":    {"internal/app", module + "internal/sandboxes/driver/fake", true},
	}

	for name, tc := range cases {
		if got := allowed(tc.pkg, tc.imp); got != tc.ok {
			t.Errorf("%s: allowed(%s, %s) = %v, want %v", name, tc.pkg, tc.imp, got, tc.ok)
		}
	}
}

func TestArch_RejectsACrossContextImport(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		pkg, imp string
		ok       bool
	}{
		"slice to own domain":      {sliceAskQuestion, module + "internal/inbox/domain", true},
		"slice to other domain":    {sliceAskQuestion, module + "internal/projects/domain", false},
		"slice to other slice":     {sliceAskQuestion, module + "internal/inbox/listinbox", false},
		"slice to platform":        {sliceAskQuestion, module + "internal/platform/bus", true},
		"domain to own context":    {"internal/inbox/domain", module + sliceAskQuestion, false},
		"platform to a context":    {"internal/platform/bus", module + "internal/inbox/domain", false},
		"platform to contracts":    {"internal/platform/bus", module + "contracts", true},
		"anything to the std lib":  {"internal/inbox/domain", "encoding/json", true},
		"host daemon to platform":  {machineDaemon, module + "internal/platform/hostpb", true},
		"host daemon to hub":       {machineDaemon, module + "internal/hosts/domain", false},
		"host daemon to agents":    {machineDaemon, module + agentsDomain + "/mission", true},
		"host daemon to rex":       {machineDaemon, module + agentsDomain + "/rex", true},
		"host daemon to review":    {machineDaemon, module + agentsDomain + "/review", false},
		"host daemon to telemetry": {machineDaemon, module + agentsDomain + "/telemetry", false},
		"host daemon to old root":  {machineDaemon, module + agentsDomain, false},
		"host daemon to a slice":   {machineDaemon, module + sliceDispatch, false},
		// INK-53 phase 7: the machine daemon is split; its packages form a DAG.
		"daemon root to spool":       {machineDaemon, module + machineDaemon + "/spool", true},
		"daemon root to missions":    {machineDaemon, module + machineDaemon + "/missions", true},
		"spool to ledger":            {machineDaemon + "/spool", module + machineDaemon + "/ledger", false},
		"ledger to missions":         {machineDaemon + "/ledger", module + machineDaemon + "/missions", false},
		"ledger to root":             {machineDaemon + "/ledger", module + machineDaemon, false},
		"projects to missions":       {machineDaemon + "/projects", module + machineDaemon + "/missions", false},
		"questions to spool":         {machineDaemon + "/questions", module + machineDaemon + "/spool", true},
		"questions to missions":      {machineDaemon + "/questions", module + machineDaemon + "/missions", false},
		"missions to spool":          {machineDaemon + "/missions", module + machineDaemon + "/spool", true},
		"missions to ledger":         {machineDaemon + "/missions", module + machineDaemon + "/ledger", true},
		"missions to questions":      {machineDaemon + "/missions", module + machineDaemon + "/questions", false},
		"missions to branches":       {machineDaemon + "/missions", module + machineDaemon + "/branches", false},
		"branches to missions":       {machineDaemon + "/branches", module + machineDaemon + "/missions", true},
		"branches to questions":      {machineDaemon + "/branches", module + machineDaemon + "/questions", false},
		"unknown daemon package":     {machineDaemon, module + machineDaemon + "/nothing", false},
		"missions to agents runtime": {machineDaemon + "/missions", module + agentsDomain + "/runtime", true},
		"missions to agents review":  {machineDaemon + "/missions", module + agentsDomain + "/review", false},
		"spool to agents domain":     {machineDaemon + "/spool", module + agentsDomain + "/runtime", false},
		"questions to agents domain": {machineDaemon + "/questions", module + agentsDomain + "/runtime", false},
		"branches to agents domain":  {machineDaemon + "/branches", module + agentsDomain + "/runtime", false},
		"daemon part to hub":         {machineDaemon + "/missions", module + "internal/hosts/domain", false},
		"daemon part to platform":    {machineDaemon + "/spool", module + "internal/platform/hostpb", true},
		"cli root to clikit":         {cliRoot, module + "internal/cli/clikit", true},
		"cli root to spec":           {cliRoot, module + "internal/cli/spec", true},
		"cli root to unknown":        {cliRoot, module + "internal/cli/nothing", false},
		"clikit to platform":         {cliRoot + "/clikit", module + "internal/platform/api", true},
		"clikit to questions":        {cliRoot + "/clikit", module + "internal/cli/questions", false},
		"questions to clikit":        {"internal/cli/questions", module + "internal/cli/clikit", true},
		"questions to inbox domain":  {"internal/cli/questions", module + "internal/inbox/domain", true},
		"questions to scout":         {"internal/cli/questions", module + "internal/cli/scout", false},
		"scout to questions":         {"internal/cli/scout", module + "internal/cli/questions", true},
		"scout to spec":              {"internal/cli/scout", module + "internal/cli/spec", false},
		"mission to questions":       {"internal/cli/mission", module + "internal/cli/questions", false},
		"mission to inbox domain":    {"internal/cli/mission", module + "internal/inbox/domain", false},
		"hook to hookprovider":       {"internal/cli/hook", module + agentsDomain + "/hookprovider/claude", true},
		"hook to rex":                {"internal/cli/hook", module + agentsDomain + "/rex", false},
		"host to daemon spool":       {"internal/cli/host", module + machineDaemon + "/spool", true},
		"host to agents review":      {"internal/cli/host", module + agentsDomain + "/review", false},
		"spec to workflowkit":        {"internal/cli/spec", module + "internal/specflow/domain/workflowkit", true},
		"spec to the app":            {"internal/cli/spec", module + "internal/app", false},
		"check to clikit":            {cliCheck, module + "internal/cli/clikit", true},
		"check to questions":         {cliCheck, module + "internal/cli/questions", true},
		"check to workflowkit":       {cliCheck, module + "internal/specflow/domain/workflowkit", true},
		"check to the app":           {cliCheck, module + "internal/app", false},
		"hub to cli":                 {"internal/inbox/askquestion", module + "internal/cli/clikit", false},
		"hub to host daemon":         {"internal/hosts/hostlink", module + machineDaemon, false},
		"branch to hosts domain":     {sliceRelayBranch, module + "internal/hosts/domain", true},
		"branch to agents domain":    {sliceRelayBranch, module + agentsDomain + "/runtime", false},
		"branch to dispatch":         {sliceRelayBranch, module + sliceDispatch, false},
		// INK-53 phase 1: a context's module wires its own slices and nothing else.
		"module to own slice":           {inboxModule, module + sliceAskQuestion, true},
		"module to own domain":          {inboxModule, module + "internal/inbox/domain", true},
		"module to other slice":         {inboxModule, module + "internal/projects/registerproject", false},
		"module to other ctx":           {inboxModule, module + "internal/projects/domain", false},
		"module to platform":            {inboxModule, module + "internal/platform/module", true},
		"orders module to own slice":    {"internal/orders/module", module + "internal/orders/manage", true},
		"orders module to steward":      {"internal/orders/module", module + stewardDomain + "/provider", false},
		"knowledge module to own slice": {"internal/knowledge/module", module + "internal/knowledge/manage", true},
		"knowledge module to agents":    {"internal/knowledge/module", module + agentsDomain + "/mission", false},
		"knowledge report to scope":     {knowledgeDomain + "/report", module + knowledgeDomain + "/scope", true},
		"knowledge enrich to other ctx": {knowledgeDomain + "/enrich", module + "internal/agents/domain/mission", false},
		"steward module to own slice":   {"internal/steward/module", module + "internal/steward/chat", true},
		"steward module to orders":      {"internal/steward/module", module + "internal/orders/manage", false},
		"slice to own module":           {sliceAskQuestion, module + inboxModule, false},
		"domain to own module":          {"internal/inbox/domain", module + inboxModule, false},
		"agents module to own slice":    {agentsModule, module + sliceDispatch, true},
		"agents module to own domain":   {agentsModule, module + agentsDomain + "/mission", true},
		// INK-53 phase 3: the domain is a tree of sub-packages; slices and
		// siblings may import them, a sub-package never imports a slice.
		"slice to agents sub-package":     {sliceDispatch, module + agentsDomain + "/mission", true},
		"slice to agents hookprovider":    {"internal/agents/recordactivity", module + agentsDomain + "/hookprovider/claude", true},
		"sub-package to sibling":          {agentsDomain + "/mission", module + agentsDomain + "/activity", true},
		"sub-package to its slice":        {agentsDomain + "/mission", module + sliceDispatch, false},
		"sub-package to other context":    {agentsDomain + "/rex", module + "internal/hosts/domain", false},
		"other context to agents sub-pkg": {"internal/hosts/relaybranch", module + agentsDomain + "/rex", false},
		"agents module to review":         {agentsModule, module + agentsDomain + "/review", true},
		"agents module to other ctx":      {agentsModule, module + "internal/hosts/relaybranch", false},
		"slice to agents module":          {sliceDispatch, module + agentsModule, false},
		// Split of dispatchmission: its helpers are domain sub-packages, which
		// import no slice and no other context.
		"dispatch to folders":        {sliceDispatch, module + agentsDomain + "/folders", true},
		"dispatch to githost":        {sliceDispatch, module + agentsDomain + "/githost", true},
		"dispatch to hostlaunch":     {sliceDispatch, module + agentsDomain + "/hostlaunch", true},
		"folders to dispatch":        {agentsDomain + "/folders", module + sliceDispatch, false},
		"hostlaunch to dispatch":     {agentsDomain + "/hostlaunch", module + sliceDispatch, false},
		"githost to other ctx":       {agentsDomain + "/githost", module + "internal/hosts/domain", false},
		"scout module to its slice":  {scoutModule, module + "internal/scout/manage", true},
		"scout module to other ctx":  {scoutModule, module + "internal/projects/domain", false},
		"worlds module to its slice": {worldsModule, module + "internal/worlds/selectworld", true},
		"worlds module to other ctx": {worldsModule, module + "internal/scout/domain", false},
		"ink module to its slice":    {inkModule, module + "internal/ink/adddevice", true},
		"ink module to other ctx":    {inkModule, module + "internal/pages/domain", false},
	}

	for name, tc := range cases {
		if got := allowed(tc.pkg, tc.imp); got != tc.ok {
			t.Errorf("%s: allowed(%s, %s) = %v, want %v", name, tc.pkg, tc.imp, got, tc.ok)
		}
	}
}

// TestArch_OnlyRelayBranchWritesToGitHub: on the hub one file runs git fetch and
// git push, with the limits of section 8; the host daemon fetches its own clone.
func TestArch_OnlyRelayBranchWritesToGitHub(t *testing.T) {
	t.Parallel()

	root := filepath.Join("..", "..")
	only := sliceRelayBranch + "/git.go"

	var found []string

	for _, dir := range []string{"cmd", "internal"} {
		err := filepath.WalkDir(filepath.Join(root, dir), func(path string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return err
			}

			rel, _ := filepath.Rel(root, path)
			if rel = filepath.ToSlash(rel); strings.HasPrefix(rel, machineDaemon+"/") {
				return nil
			}

			if gitVerbs(t, path) && rel != only {
				found = append(found, rel)
			}

			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}

	if len(found) > 0 {
		t.Fatalf("only %s may run git fetch or git push on the hub:\n  %s", only, strings.Join(found, "\n  "))
	}

	if !gitVerbs(t, filepath.Join(root, only)) {
		t.Fatalf("%s runs neither git fetch nor git push: the test looks for the wrong words", only)
	}
}

// gitVerbs is true when the file has "fetch" or "push" as a string of its own.
func gitVerbs(t *testing.T, path string) bool {
	t.Helper()

	f, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.SkipObjectResolution)
	if err != nil {
		t.Fatal(err)
	}

	has := false

	ast.Inspect(f, func(n ast.Node) bool {
		if lit, ok := n.(*ast.BasicLit); ok && lit.Kind == token.STRING && (lit.Value == `"fetch"` || lit.Value == `"push"`) {
			has = true
		}

		return !has
	})

	return has
}

func TestArch_CLIDoesNotImportDuckIndex(t *testing.T) {
	t.Parallel()

	root := filepath.Join("..", "..")
	isolatedDirs := []string{
		"cmd/agentink-cli",
		"internal/cli",
		"internal/platform/api",
		"internal/platform/client",
		"internal/platform/config",
	}

	var violations []string

	for _, dir := range isolatedDirs {
		err := filepath.WalkDir(filepath.Join(root, dir), func(path string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return err
			}

			rel, _ := filepath.Rel(root, path)
			for _, imp := range imports(t, path) {
				if strings.Contains(imp, "internal/platform/duckindex") || strings.Contains(imp, "duckdb-go") {
					violations = append(violations, rel+" imports "+imp)
				}
			}

			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}

	if len(violations) > 0 {
		t.Fatalf("bin/agentink-cli must not link DuckDB (ADR 0012):\n  %s", strings.Join(violations, "\n  "))
	}

	assertNoTransitiveDuckDB(t, root)
}

func assertNoTransitiveDuckDB(t *testing.T, root string) {
	t.Helper()

	cmd := exec.CommandContext(context.Background(), "go", "list", "-deps", "./cmd/agentink-cli")
	cmd.Dir = root

	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("go list -deps ./cmd/agentink-cli: %v\n%s", err, out)
	}

	for _, pkg := range strings.Split(string(out), "\n") {
		if strings.Contains(pkg, "internal/platform/duckindex") || strings.Contains(pkg, "duckdb-go") {
			t.Fatalf("cmd/agentink-cli transitively depends on DuckDB package %q (ADR 0012)", pkg)
		}
	}
}

// backupsRoot is the backups context (INK-52, ADR 0050).
const backupsRoot = "internal/backups"

// backupFiles walks the non-test Go files of the backups context.
func backupFiles(t *testing.T, visit func(rel, pkgDir, path string)) {
	t.Helper()

	root := filepath.Join("..", "..")

	err := filepath.WalkDir(filepath.Join(root, backupsRoot), func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}

		rel, _ := filepath.Rel(root, path)
		visit(rel, filepath.ToSlash(filepath.Dir(rel)), path)

		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// TestArch_BackupsDomainIsPure: the domain does no file, network, process or database I/O of its own;
// the ports carry it (ADR 0001, INK-52).
func TestArch_BackupsDomainIsPure(t *testing.T) {
	t.Parallel()

	impure := []string{"os", "os/exec", "net", "net/http", "database/sql", "path/filepath", "io/ioutil"}

	backupFiles(t, func(rel, pkgDir, path string) {
		if pkgDir != backupsRoot+"/domain" {
			return
		}

		for _, imp := range imports(t, path) {
			if slices.Contains(impure, imp) || strings.Contains(imp, "internal/platform/duckindex") || strings.Contains(imp, "duckdb-go") {
				t.Errorf("%s imports %s: the backups domain is pure", rel, imp)
			}
		}
	})
}

// TestArch_BackupsOnlyTheSnapshotterTouchesDuckDB: agentink-cli and the clients never link DuckDB
// (ADR 0012, ADR 0071); inside the context only the snapshotter reaches the index.
func TestArch_BackupsOnlyTheSnapshotterTouchesDuckDB(t *testing.T) {
	t.Parallel()

	backupFiles(t, func(rel, pkgDir, path string) {
		for _, imp := range imports(t, path) {
			if (strings.Contains(imp, "internal/platform/duckindex") || strings.Contains(imp, "duckdb-go")) && pkgDir != backupsRoot+"/snapshot" {
				t.Errorf("%s imports %s: only internal/backups/snapshot may reach the index", rel, imp)
			}
		}
	})
}

// TestArch_BackupsNeverHandJoinTheDataDirectory: every path under the data directory comes from
// internal/platform/layout (INK-69 H1), so a backup cannot disagree with the hub about where data lives.
func TestArch_BackupsNeverHandJoinTheDataDirectory(t *testing.T) {
	t.Parallel()

	backupFiles(t, func(rel, _, path string) {
		f, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
		if err != nil {
			t.Fatal(err)
		}

		ast.Inspect(f, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}

			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok || sel.Sel.Name != "Join" {
				return true
			}

			for _, a := range call.Args {
				if strings.Contains(strings.ToLower(exprName(a)), "datadir") {
					t.Errorf("%s hand-joins the data directory; use internal/platform/layout", rel)
				}
			}

			return true
		})
	})
}

func exprName(e ast.Expr) string {
	switch v := e.(type) {
	case *ast.Ident:
		return v.Name
	case *ast.SelectorExpr:
		return exprName(v.X) + "." + v.Sel.Name
	}

	return ""
}
