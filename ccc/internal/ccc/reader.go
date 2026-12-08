package ccc

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"go.kenn.io/agentsview/internal/config"
	"go.kenn.io/agentsview/internal/parser"
	"go.kenn.io/agentsview/internal/pathutil"
)

// ErrNotFound reports that a reference resolved to nothing a provider can read. Callers distinguish
// it from a provider failure so an inspection can say "not found" instead of "broken".
var ErrNotFound = errors.New("session not found")

// ErrProviderFailed reports that a provider resolved a source but could not produce a session from it.
// Two shapes reach it: a parse outcome that carries operational source errors and no result, and a
// fingerprint or a parse that failed at the I/O level -- a file that moved under a provider that had
// already classified it, a permission failure, a store the provider could not open -- which Read wraps
// with this sentinel rather than letting a bare error escape, because the two are the same answer to a
// caller. It is not absence -- the session may well exist; the provider failed to read it -- so a caller
// reports the provider's own diagnostics instead of "not found". The inherited Cursor provider reports a
// retryable store-enrichment failure the first way (internal/parser's cursor_provider.go carries the
// operational error in ParseOutcome.SourceErrors with a nil Go error for retry classification, so only
// the outcome says it happened). An inspection can still fall back to an archive that holds the session,
// but it must not report the failure as if nothing were there.
var ErrProviderFailed = errors.New("provider could not read the source")

// ErrPartialSource reports a source a provider read only in part: the parse produced at least one
// session and said its result set is incomplete (ParseOutcome.ResultSetComplete false), because one or
// more other members of the same source failed -- the inherited shape internal/parser's
// TestOpenClawSQLiteStoreMalformedMemberIsolation pins, one readable member of a container and two
// malformed ones. It is not absence (the sessions the parse returned exist) and not a session either:
// which conversation a *path* names is exactly what an incomplete read cannot say, so the reader
// refuses to answer a path reference with the members it happened to read and reports the provider's
// diagnostics instead. A reference that names a session id is unaffected: the identity it asked for is
// in the outcome or not, whatever else the source holds. An inspection can still consult an archive
// that holds the session, and the identities the parse did read travel in the error so the caller can
// name one of them explicitly.
var ErrPartialSource = errors.New("provider could not read every session in the source")

// ErrNoTransferableConversation reports a source the provider resolved and read in full that produced no
// session at all. A trace can hold span records -- token usage, timing, agent metadata -- and no record
// of a prompt, a response or a tool, so there is no conversation a target could be given: a conversion
// reports this answer instead of writing turns no record holds. It travels with ErrNotFound, because an
// archive may still hold the session an earlier read recorded.
var ErrNoTransferableConversation = errors.New("no transferable conversation")

// ErrSourceDisabled reports a provider the configuration disables for local ingestion
// (config.Config.DisabledAgents, "Disabling Session Providers" in docs/configuration.md): the provider
// exists and its ids still resolve, but the inherited setting keeps it out of local discovery, so this
// reader has no factory to read its sessions with. It is deliberately not "no such provider" and not
// "no such session": the setting restricts local ingestion only, and a session the provider recorded
// earlier remains available from an archive, so a caller that can consult one must keep it in reach
// instead of reporting the session as unreadable. The message keeps the inherited phrase ("disabled in
// this configuration") so a reader of the error sees the setting's own words.
var ErrSourceDisabled = errors.New("disabled in this configuration")

// AmbiguousError reports a reference that matches more than one source. The candidates are returned
// instead of a guess, which is what the design asks for when an identifier is ambiguous.
type AmbiguousError struct {
	Ref        Ref
	Candidates []string
}

func (e *AmbiguousError) Error() string {
	return fmt.Sprintf("%s:%s matches %d sources: %s",
		e.Ref.Provider, e.Ref.ID, len(e.Candidates), strings.Join(e.Candidates, ", "))
}

// SourceReader reads native agent sessions through the inherited AgentsView providers. It holds no
// global state; the provider set and roots come from the configuration it was built with.
type SourceReader struct {
	cfg       config.Config
	factories map[parser.AgentType]parser.ProviderFactory
}

// NewSourceReader builds a reader over the providers the configuration enables. The provider set is
// the same one the inherited sync engine uses (metadata-bound, disabled agents dropped), so a
// session this reader finds is one a sync would find.
func NewSourceReader(cfg config.Config) *SourceReader {
	factories := make(map[parser.AgentType]parser.ProviderFactory)
	for _, factory := range cfg.LocalProviderFactories() {
		factories[factory.Definition().Type] = factory
	}
	return &SourceReader{cfg: cfg, factories: factories}
}

// Providers lists the provider identifiers this reader can resolve, sorted: the enabled registry
// providers together with the stored agent labels that have no registry entry of their own.
//
// The second half is where Freebuff lives. It is not a provider (it has no registry entry, no config
// key and no factory), but it *is* a label the Codebuff provider writes -- parser.ProviderStoredAgents
// records exactly that -- and a label this reader resolves a reference through (resolveFactory, via
// storedAgentOwner) is one a caller may name, so the list a "known:" message prints has to hold it.
func (r *SourceReader) Providers() []string {
	labels := make(map[string]struct{}, len(r.factories))
	for agent := range r.factories {
		for _, stored := range parser.ProviderStoredAgents(agent) {
			labels[string(stored)] = struct{}{}
		}
	}
	providers := make([]string, 0, len(labels))
	for label := range labels {
		providers = append(providers, label)
	}
	sort.Strings(providers)
	return providers
}

// AgentLabel returns the provider's display name, and whether the provider exists at all.
//
// A stored agent label that has no registry entry of its own (Freebuff) therefore has no display name
// here: the registry is the only place a display name comes from, and inventing a second one is what
// this increment must not do. A session's own agent label still travels with the read -- the parsed
// session and the archive row both carry it -- so a reference written with such a label is reported by
// what its session recorded rather than by a name this lookup made up.
func (r *SourceReader) AgentLabel(provider string) (string, bool) {
	def, ok := parser.AgentByType(parser.AgentType(provider))
	if !ok {
		return "", false
	}
	return def.DisplayName, true
}

// KnownProvider reports whether a provider name is one this engine resolves: a registry provider, or a
// stored agent label of one that has no registry entry of its own.
//
// The Codebuff provider does not label all of its sessions with its own name -- it writes free-tier
// sessions under the Freebuff label (parser.ProviderStoredAgents records exactly that, and
// internal/parser's own capability helpers map AgentFreebuff onto the Codebuff def for the same reason)
// -- so `freebuff:<project>:<timestamp>` is a session identity an archive reports and a caller may
// write. It is a name check only: whether that provider is *enabled* in this configuration is a
// separate answer the reader gives (ErrSourceDisabled), and one a caller with no configuration in hand
// should not be given here.
func KnownProvider(provider string) bool {
	_, ok := storedAgentOwner(parser.AgentType(provider))
	return ok
}

// storedAgentOwner answers the registry provider whose stored session labels include agent.
//
// A name that is such a label names that provider's sessions; it is not a provider of its own and not an
// unknown one. The registry is asked first, so a registered provider is always its own owner.
func storedAgentOwner(agent parser.AgentType) (parser.AgentType, bool) {
	if _, ok := parser.AgentByType(agent); ok {
		return agent, true
	}
	for _, def := range parser.Registry {
		for _, stored := range parser.ProviderStoredAgents(def.Type) {
			if stored == agent {
				return def.Type, true
			}
		}
	}
	return "", false
}

// providerStoredAgentNames answers the archive's `agent` column spellings of the labels a provider's
// rows may carry, for a query that takes agent names.
func providerStoredAgentNames(provider string) []string {
	stored := parser.ProviderStoredAgents(parser.AgentType(provider))
	names := make([]string, 0, len(stored))
	for _, agent := range stored {
		names = append(names, string(agent))
	}
	return names
}

// providerStoresAgent reports whether a session an archive row records under the agent label agent is
// one the provider provider wrote.
//
// Every archive lookup that decides "is this row the provider's session?" goes through this predicate
// rather than comparing the label with the provider's name, because the inherited mapping
// (parser.ProviderStoredAgents) makes those the same question only for providers that have one label:
// an exact-name comparison drops the Codebuff provider's Freebuff rows, which is how a session that was
// read from its source stopped being findable in the archive once that source was gone.
func providerStoresAgent(provider, agent string) bool {
	for _, stored := range parser.ProviderStoredAgents(parser.AgentType(provider)) {
		if string(stored) == agent {
			return true
		}
	}
	return false
}

// provider builds one provider instance bound to the configured roots.
func (r *SourceReader) provider(def parser.AgentDef, factory parser.ProviderFactory) parser.Provider {
	return factory.NewProvider(parser.ProviderConfig{
		Roots:   r.cfg.ResolveDirs(def.Type),
		Machine: r.cfg.InstallationID,
		// The configured root-to-machine labels are part of the provider's own configuration, not a
		// sync detail: the Antigravity and Cursor providers read them to treat a root that belongs to
		// another machine as remote metadata (`ProviderConfig.SourceMachines`). A reader that dropped
		// the mapping would read a foreign root as a local one -- inferring a working directory and a
		// project from *this* machine's filesystem for a session recorded on another.
		SourceMachines: r.cfg.SourceMachines[def.Type],
	})
}

// machineForSource is the machine the resolved source's session belongs to.
//
// The inherited sync engine resolves it the same way (internal/sync's machineForProviderSource, which
// asks machineForPath for the source's configured root): the longest configured root that contains the
// path names the machine, and a source under no configured root belongs to this machine. It is what the
// provider is told at parse time, so it is the machine the parsed session records for itself -- the
// label the configuration gave the root, not this installation's identity.
func (r *SourceReader) machineForSource(agent parser.AgentType, source parser.SourceRef) string {
	path := source.ConfiguredRoot
	if path == "" {
		path = source.DisplayPath
	}
	if machine, ok := configuredMachineForPath(r.cfg.SourceMachines[agent], path); ok {
		return machine
	}
	return r.cfg.InstallationID
}

// configuredMachineForPath answers the machine a configured mapping labels a path with, mirroring the
// inherited lookup (internal/sync's configuredMachineForPath): the *longest* configured root that
// contains the path decides, so a path below a labelled root keeps that root's machine, and a path no
// configured root answers for is not labelled at all. Both sides of the comparison are resolved with
// pathutil.LocalComparisonKey, the inherited spelling that makes the answer the same on a
// case-insensitive filesystem.
func configuredMachineForPath(machines map[string]string, path string) (string, bool) {
	if len(machines) == 0 {
		return "", false
	}
	key, err := pathutil.LocalComparisonKey(path)
	if err != nil {
		return "", false
	}
	bestRoot, machine := "", ""
	for root, candidate := range machines {
		cleanRoot, err := pathutil.LocalComparisonKey(root)
		if err != nil || len(cleanRoot) <= len(bestRoot) || !pathWithinRoot(key, cleanRoot) {
			continue
		}
		bestRoot, machine = cleanRoot, candidate
	}
	return machine, bestRoot != ""
}

// pathWithinRoot reports whether path is root itself or lies below it. It is the containment test the
// inherited machine lookup applies (internal/sync's pathWithinRoot): a sibling that merely shares a
// prefix ("/r/other" against "/r/one") is not inside the root.
func pathWithinRoot(path, root string) bool {
	relative, err := filepath.Rel(root, path)
	if err != nil {
		return false
	}
	return relative != ".." && !strings.HasPrefix(relative, ".."+string(filepath.Separator))
}

func (r *SourceReader) resolveFactory(provider string) (parser.AgentDef, parser.ProviderFactory, error) {
	def, ok := parser.AgentByType(parser.AgentType(provider))
	if !ok {
		// A name that is not a registry entry of its own but is a stored agent label of a registered
		// provider is resolved through the provider that writes it (storedAgentOwner): a Freebuff
		// session was read by the Codebuff provider, whose rooted filesystem layout and parse are what
		// its label needs, and the archive reports `freebuff:<project>:<timestamp>` as such a session's
		// identity -- so refusing the label as unknown would leave the identifier an archive hands back
		// unusable. The enabled-factory check below still decides whether that provider may be read at
		// all, so a disabled Codebuff refuses `freebuff:<id>` with the same ErrSourceDisabled the
		// setting's own docs describe.
		owner, stored := storedAgentOwner(parser.AgentType(provider))
		if !stored {
			return parser.AgentDef{}, nil, fmt.Errorf("unknown provider %q (known: %s)",
				provider, strings.Join(r.Providers(), ", "))
		}
		def, ok = parser.AgentByType(owner)
		if !ok {
			// Unreachable while storedAgentOwner answers registry types only; refused rather than
			// carried as a zero def, which would be read from the wrong roots.
			return parser.AgentDef{}, nil, fmt.Errorf("provider %q has no registry definition", owner)
		}
	}
	factory, ok := r.factories[def.Type]
	if !ok {
		// The provider is in the registry, so being absent from the factory map is exactly the
		// configuration's disabled-agent exclusion: NewSourceReader builds that map from
		// config.LocalProviderFactories, which drops a provider only when AgentDisabled reports it, and
		// parser.ProviderFactories panics for a registry entry with no factory of its own.
		return def, nil, fmt.Errorf("provider %q is %w", provider, ErrSourceDisabled)
	}
	return def, factory, nil
}

// ErrNoLocalSource reports a reference that names a host: a session synced from another machine has no
// source file on this one, which is what the inherited engine says about one too (its FindSourceFile
// answers "" for a `host~...` id). Callers report it as a source that is not readable here rather than
// as a failure -- an archive can hold the session -- but they must never answer it with a local session
// that merely shares the native id.
var ErrNoLocalSource = errors.New("host-qualified session has no local source")

// Resolve finds the source a reference names without parsing it.
func (r *SourceReader) Resolve(ctx context.Context, ref Ref) (parser.SourceRef, bool, error) {
	def, factory, err := r.resolveFactory(ref.Provider)
	if err != nil {
		return parser.SourceRef{}, false, err
	}
	if strings.TrimSpace(ref.ID) == "" {
		return parser.SourceRef{}, false, fmt.Errorf("%s: empty session id", ref.Provider)
	}
	return resolveWith(ctx, r.provider(def, factory), r.cfg.ResolveDirs(def.Type), def, ref)
}

// resolveWith asks one provider instance for the reference's source.
//
// A reference that names a filesystem path is offered as a stored path under every spelling it may
// have (referencePaths: a relative one is relative to a configured root), because providers resolve a
// real path to its session identity; a path no provider claims is then classified as a changed path,
// and a classification that yields several candidates is reported as ambiguous rather than resolved to
// the first one. A reference that names a host is refused: the inherited providers would strip the host
// and answer with this machine's session of the same native id.
func resolveWith(
	ctx context.Context, provider parser.Provider, roots []string, def parser.AgentDef, ref Ref,
) (parser.SourceRef, bool, error) {
	id := ref.ID
	if strings.HasPrefix(id, ref.Provider+":") {
		id = strings.TrimPrefix(id, ref.Provider+":")
	}
	if looksLikePath(id) {
		return resolvePathReference(ctx, provider, referencePaths(roots, id), ref)
	}
	if host, _, ok := hostQualifiedReference(ref); ok {
		// A remote session's identity is the one the reference named. The providers cannot read it from
		// here (parser.ProviderNormalizeRawSessionID drops the host and searches this machine), so the
		// reader says there is no local source instead of reporting a different conversation.
		return parser.SourceRef{}, false, fmt.Errorf("%w: %s (host %s)", ErrNoLocalSource, ref.ID, host)
	}
	request := parser.ProviderFindRequestWithRawSessionID(def, parser.FindSourceRequest{RawSessionID: id})
	source, found, err := provider.FindSource(ctx, request)
	if err != nil {
		return parser.SourceRef{}, false, resolutionFailure(ref.Provider, err)
	}
	return source, found, nil
}

// resolutionFailure classifies a provider's own resolution failure: the reference was offered to the
// provider, and the provider could not answer which source it names. It travels as ErrProviderFailed --
// the sentinel readForConversion's fallback gate accepts, whose documented meaning is "a provider was
// asked for the reference and could not produce a source from it" -- because the source side did not
// answer and an archive may still hold the session: the same shape as a fingerprint or a parse that
// could not read the bytes, which used to be returned bare and stopped a conversion short of an
// archive that holds the session (continue.go's readForConversion, internal/ccc/reader.go's Read).
//
// This reader's own answers are not wrapped: an ambiguity is a report the caller resolves the reference
// with, never a failure to hand to another side, and ErrNoLocalSource already says the source side has
// no local file for the reference.
func resolutionFailure(provider string, err error) error {
	return fmt.Errorf("%w: resolving %s: %w", ErrProviderFailed, provider, err)
}

// referencePaths returns the filesystem spellings a path reference may be stored under.
//
// An absolute reference is itself, cleaned, and a home-prefixed one is offered as it was written:
// expanding `~` is the shell's job, nothing in the inherited providers does it, and joining it to a
// root would invent a path under a directory named `~`. A relative one is resolved against each
// configured provider root: the inherited providers compare a candidate with their own absolute roots
// (the Claude provider resolves the pair with filepath.Rel) and reject a mixed absolute/relative pair,
// and the archive stores the absolute path `sessions.file_path` was written with, so a relative spelling
// matches neither. The roots a relative path is relative to are the ones the configuration gives the
// provider -- the only reading that does not depend on the working directory of the process doing the
// inspecting. A provider with no configured roots leaves the reference as it was written, which is all a
// provider without roots could answer anyway, and a root listed twice is asked about once, since the
// answer cannot differ.
func referencePaths(roots []string, id string) []string {
	cleaned := filepath.Clean(id)
	if filepath.IsAbs(cleaned) || len(roots) == 0 || strings.HasPrefix(cleaned, "~") {
		return []string{cleaned}
	}
	paths := make([]string, 0, len(roots))
	seen := make(map[string]struct{}, len(roots))
	for _, root := range roots {
		joined := filepath.Clean(filepath.Join(root, cleaned))
		if _, ok := seen[joined]; ok {
			continue
		}
		seen[joined] = struct{}{}
		paths = append(paths, joined)
	}
	return paths
}

// resolvePathReference asks one provider about every spelling a path reference may be stored under.
//
// Each spelling is put through the provider's own two questions in the same order: what a stored path
// resolves to, and -- for a spelling no stored path claims -- what a changed path of that name
// classifies as. A classification is not a readable source on its own: the inherited classifiers
// answer for a path that is *absent* as well as for one that is there (jsonlMissingPathFallbackAllowed
// exists so a watcher does not drop a deletion), so a candidate no file stands behind is dropped
// (readableSources) -- otherwise a relative reference would be ambiguous between the root that holds
// the session and one that does not, and a source deleted after its archive was written would be
// reported as readable and then fail while fingerprinting instead of falling back to the archive. A
// classification that yields several readable sources for one spelling is reported as it stands,
// because the provider's answer is "these transcripts read this path" and the reference names one
// session; when several spellings resolve, the caller is told which sessions the reference could mean
// rather than being handed the first.
func resolvePathReference(
	ctx context.Context, provider parser.Provider, paths []string, ref Ref,
) (parser.SourceRef, bool, error) {
	sources := make([]parser.SourceRef, 0, len(paths))
	for _, path := range paths {
		source, found, err := provider.FindSource(ctx, parser.FindSourceRequest{StoredFilePath: path})
		if err != nil {
			return parser.SourceRef{}, false, resolutionFailure(ref.Provider, err)
		}
		if !found {
			candidates, err := provider.SourcesForChangedPath(ctx, parser.ChangedPathRequest{
				Path:      path,
				EventKind: "write",
			})
			if err != nil {
				return parser.SourceRef{}, false, resolutionFailure(ref.Provider, err)
			}
			candidates = readableSources(path, candidates)
			switch len(candidates) {
			case 0:
				continue
			case 1:
				source = candidates[0]
			default:
				return parser.SourceRef{}, false, &AmbiguousError{
					Ref: ref, Candidates: displayedPaths(candidates),
				}
			}
		}
		sources = append(sources, source)
	}
	switch len(sources) {
	case 0:
		return parser.SourceRef{}, false, nil
	case 1:
		return sources[0], true, nil
	default:
		return parser.SourceRef{}, false, &AmbiguousError{Ref: ref, Candidates: displayedPaths(sources)}
	}
}

// readableSources keeps the changed-path classifications a file actually stands behind.
//
// The inherited providers classify a path that does not exist -- deliberately, so a deletion is not
// dropped by the watcher -- and construct a source from the path's own layout to do it. Such a
// classification is not a source this reader can read: `Fingerprint` stats the file and fails, so the
// reference would be answered with a source that cannot be read, and a caller would lose the archive
// that holds the session to that error. A candidate is therefore kept when a regular file stands
// behind it -- the spelling that was asked about, or the path the provider says that spelling is (a
// companion file's owning transcript, a store member's container file) -- and the same predicate the
// providers' own stored-path lookup applies is what decides (parser.IsRegularFile, which is what
// keeps a changed *present* path's classification): a reference no file stands behind resolves
// nothing here, which is what lets an inspection report the archive instead.
func readableSources(spelling string, candidates []parser.SourceRef) []parser.SourceRef {
	spellingPresent := parser.IsRegularFile(spelling)
	kept := make([]parser.SourceRef, 0, len(candidates))
	for _, candidate := range candidates {
		if spellingPresent || parser.IsRegularFile(candidate.FingerprintKey) {
			kept = append(kept, candidate)
		}
	}
	return kept
}

// displayedPaths names sources by the path a caller can act on, for an ambiguity report.
func displayedPaths(sources []parser.SourceRef) []string {
	names := make([]string, 0, len(sources))
	for _, source := range sources {
		names = append(names, source.DisplayPath)
	}
	return names
}

// looksLikePath reports whether an identifier is meant as a filesystem path rather than a native
// session id. Session ids are single path segments, so a separator, a home prefix or a known session
// file suffix all mean "path".
func looksLikePath(id string) bool {
	if filepath.IsAbs(id) || strings.HasPrefix(id, "~") {
		return true
	}
	if strings.ContainsAny(id, `/\`) {
		return true
	}
	switch strings.ToLower(filepath.Ext(id)) {
	case ".jsonl", ".json", ".db", ".sqlite", ".sqlite3":
		return true
	}
	return false
}

// Read resolves a reference and parses it into a Conversation using the provider's own reader.
func (r *SourceReader) Read(ctx context.Context, ref Ref) (Conversation, error) {
	def, factory, err := r.resolveFactory(ref.Provider)
	if err != nil {
		return Conversation{}, err
	}
	provider := r.provider(def, factory)
	source, found, err := resolveWith(ctx, provider, r.cfg.ResolveDirs(def.Type), def, ref)
	if err != nil {
		return Conversation{}, err
	}
	if !found {
		return Conversation{}, fmt.Errorf("%w: %s:%s", ErrNotFound, ref.Provider, ref.ID)
	}
	fingerprint, err := provider.Fingerprint(ctx, source)
	if err != nil {
		// The source was resolved and could not be read: a provider failure, not absence, so the
		// sentinel travels with the reader's own message. A bare error here stopped a conversion short
		// of an archive that holds the session (continue.go's readForConversion).
		return Conversation{}, fmt.Errorf("%w: fingerprinting %s: %w",
			ErrProviderFailed, source.DisplayPath, err)
	}
	outcome, err := provider.Parse(ctx, parser.ParseRequest{
		Source:      source,
		Fingerprint: fingerprint,
		Machine:     r.machineForSource(def.Type, source),
	})
	if err != nil {
		return Conversation{}, fmt.Errorf("%w: parsing %s: %w", ErrProviderFailed, source.DisplayPath, err)
	}
	result, ok := pickResult(outcome, ref)
	if !ok {
		if ambiguous := ambiguousPathResults(outcome, ref); ambiguous != nil {
			return Conversation{}, ambiguous
		}
		// A path whose parse could not read every session the source holds names none of them: the
		// sole result is not the source's only conversation (partialPathParse), so the answer is the
		// provider's own diagnostics plus the identities it did read, never a pick.
		if partial := partialPathParse(outcome, ref); partial != nil {
			return Conversation{}, partial
		}
		// An outcome that carries operational source errors is a failure the provider classified,
		// never an answer that the session does not exist: the inherited Cursor provider reports a
		// retryable enrichment failure this way, and a caller that read it as absence would tell the
		// user to check for a session that is there.
		failure := ErrNotFound
		if len(outcome.SourceErrors) > 0 {
			failure = ErrProviderFailed
		}
		// The source resolved and the provider read it in full, and the read named no session *because
		// the source records none*: a container that holds records but no conversation (token-usage
		// spans, a trace whose prompts and responses were never recorded). That is an answer about the
		// source's content rather than a failure to reach it, so it travels as its own refusal beside
		// the absence an archive may answer. The provider's own SkipNoSession is that answer and the
		// only one: an unsupported source, a non-interactive session or one shadowed by a sidecar is
		// the provider naming a different reason, an outcome with no skip at all is a read that found
		// nothing where a session was expected (every line of a transcript malformed), and excluded
		// sessions are ones the provider deliberately left out -- none of them is a source that holds
		// no transferable conversation.
		if failure == ErrNotFound && len(outcome.Results) == 0 && outcome.ResultSetComplete &&
			outcome.SkipReason == parser.SkipNoSession && len(outcome.ExcludedSessionIDs) == 0 {
			return Conversation{}, fmt.Errorf(
				"%w: %w: %s:%s resolved, and the provider's own read produced no session (%s)",
				ErrNoTransferableConversation, ErrNotFound,
				ref.Provider, ref.ID, describeOutcome(outcome))
		}
		return Conversation{}, fmt.Errorf("%w: %s:%s produced no session (%s)",
			failure, ref.Provider, ref.ID, describeOutcome(outcome))
	}
	return conversationFromParse(result, source, fingerprint), nil
}

// pickResult chooses the parsed session a reference named.
//
// A reference that names a filesystem path names a *source*, not one of the sessions a parse of it may
// produce: the provider resolved the path to the session it belongs to, so a single result is that
// session whatever id the provider reports -- provided the parse read the source in full
// (ParseOutcome.ResultSetComplete). A path whose parse returned some members and said its result set is
// incomplete has no single session to return either: the members it missed may be the one the caller
// meant, and which conversation a path names would then be decided by whether a malformed sibling
// parses (partialPathParse reports the provider's diagnostics for that shape). A parse that produced
// several sessions (a transcript holding a DAG fork) is likewise not one session a path can single out
// -- the caller reports those candidates instead (ambiguousPathResults) rather than answering the
// reference as absent.
//
// Every other reference names a *session*, and the parse has to produce that identity. Taking the sole
// result as-is was wrong the moment a provider resolves a reference by normalising it: the Piebald
// provider looks a fork reference such as `42-7` up as its base chat 42, so a chat with no such fork
// parses to the one result `piebald:42` and an inspection reported the base conversation as the fork
// that was asked for. The sync engine makes the same check for the same reason (internal/sync's
// providerSessionSourceMtime parses the base source and requires the requested session id to appear in
// the outcome). An incomplete result set does not weaken this rule in either direction: the session a
// reference *names* is in the outcome or it is not, whatever else the source holds.
//
// The whole outcome is returned rather than only its result: a result carries the provider's own retry
// and data-version state beside its messages (parser.ParseResultOutcome), and dropping it would report
// a conversation whose session boundary the provider says is unresolved as if it were the session's
// recorded history.
func pickResult(outcome parser.ParseOutcome, ref Ref) (parser.ParseResultOutcome, bool) {
	if len(outcome.Results) == 0 {
		return parser.ParseResultOutcome{}, false
	}
	if looksLikePath(ref.ID) {
		if len(outcome.Results) == 1 && outcome.ResultSetComplete {
			return outcome.Results[0], true
		}
		return parser.ParseResultOutcome{}, false
	}
	_, raw := parser.StripHostPrefix(ref.ID)
	for _, candidate := range outcome.Results {
		if sessionIsRef(candidate.Result.Session, ref.ID, raw) {
			return candidate, true
		}
	}
	return parser.ParseResultOutcome{}, false
}

// partialPathParse reports a path reference whose parse could not read every session the source holds,
// or nil when the reference is not a path, the parse returned nothing, or the parse read the source in
// full.
//
// The inherited shape is a multi-session container that returns the members it could read and records
// the rest as source errors with ResultSetComplete false (internal/parser's
// TestOpenClawSQLiteStoreMalformedMemberIsolation: one readable member, two malformed ones, one
// result). A path names the *source*, so "the one result" is not the source's only conversation: the
// reference would silently resolve to the readable member, and the same reference would become an
// ambiguity error as soon as a malformed sibling parses -- parse failure deciding which conversation
// the caller meant. Two things travel with this refusal instead: the provider's own diagnostics (its
// source errors, through describeOutcome) and the identities the parse *did* read, so a caller can pass
// one of them back as the explicit session identity the incomplete read could not infer.
func partialPathParse(outcome parser.ParseOutcome, ref Ref) error {
	if !looksLikePath(ref.ID) || len(outcome.Results) == 0 || outcome.ResultSetComplete {
		return nil
	}
	read := make([]string, 0, len(outcome.Results))
	for _, candidate := range outcome.Results {
		read = append(read, parsedSessionName(candidate.Result.Session))
	}
	// The provider's diagnostics are appended only when it recorded any: a container whose snapshot
	// marks an entry malformed without isolating it to a session id (Trae's shape) reports the
	// incompleteness and nothing else, and "source error: none" would be noise.
	diagnostics := ""
	if len(outcome.SourceErrors) > 0 {
		diagnostics = " (" + describeOutcome(outcome) + ")"
	}
	return fmt.Errorf(
		"%w: parsing %s read %s but the provider reported the source's result set incomplete%s; "+
			"name one of those session ids instead of the path",
		ErrPartialSource, ref.ID, strings.Join(read, ", "), diagnostics)
}

// ambiguousPathResults reports the sessions a path reference's parse failed to single out, or nil when
// the reference is not a path or the parse named at most one session.
//
// One transcript can legitimately hold several sessions: a Claude Code transcript whose DAG forks
// parses to the main branch and the fork (internal/parser's TestParseClaudeSession_MetadataOnForkSessions
// shows the shape), and the Archive reports the same file path's several stored rows the same way. A
// path names a source rather than one of the sessions a parse of it produces, so the design's rule for
// an ambiguous identifier applies -- return the candidates instead of guessing -- and the parse's own
// session identities are the ones a caller can pass back.
func ambiguousPathResults(outcome parser.ParseOutcome, ref Ref) *AmbiguousError {
	if !looksLikePath(ref.ID) || len(outcome.Results) < 2 {
		return nil
	}
	candidates := make([]string, 0, len(outcome.Results))
	for _, candidate := range outcome.Results {
		candidates = append(candidates, parsedSessionName(candidate.Result.Session))
	}
	return &AmbiguousError{Ref: ref, Candidates: candidates}
}

// parsedSessionName names a parsed session for an ambiguity report: the stored identity the provider
// reports, or its native id when the parse recorded no stored one.
func parsedSessionName(session parser.ParsedSession) string {
	if session.ID != "" {
		return session.ID
	}
	return session.SourceSessionID
}

// sessionIsRef reports whether a parsed session is the one a reference's identifier names: the id the
// caller wrote (the provider-prefixed spelling), the native id that spelling ends in, or the raw id the
// reference named inside it.
func sessionIsRef(session parser.ParsedSession, id, raw string) bool {
	return session.SourceSessionID == raw || session.ID == id || strings.HasSuffix(session.ID, ":"+raw)
}

// describeOutcome explains an empty parse result without inventing one.
func describeOutcome(outcome parser.ParseOutcome) string {
	parts := []string{}
	if outcome.SkipReason != parser.SkipNone {
		parts = append(parts, "skipped: "+skipReasonText(outcome.SkipReason))
	}
	for _, sourceErr := range outcome.SourceErrors {
		target := sourceErr.DisplayPath
		if target == "" {
			target = sourceErr.SessionID
		}
		if target == "" {
			target = sourceErr.SourceKey
		}
		parts = append(parts, fmt.Sprintf("source error on %s: %v", target, sourceErr.Err))
	}
	if len(outcome.ExcludedSessionIDs) > 0 {
		parts = append(parts, fmt.Sprintf("%d excluded session(s)", len(outcome.ExcludedSessionIDs)))
	}
	if len(parts) == 0 {
		parts = append(parts, "the provider reported no result")
	}
	return strings.Join(parts, "; ")
}

// skipReasonText names the provider's own skip reasons; the enum has no String method, and an
// inspection that reported a bare number would be unreadable.
func skipReasonText(reason parser.SkipReason) string {
	switch reason {
	case parser.SkipNoSession:
		return "no session at this source"
	case parser.SkipUnsupportedSource:
		return "unsupported source"
	case parser.SkipNonInteractive:
		return "non-interactive session"
	case parser.SkipShadowedBySidecar:
		return "shadowed by a sidecar source"
	default:
		return fmt.Sprintf("reason %d", reason)
	}
}

func conversationFromParse(
	outcome parser.ParseResultOutcome, source parser.SourceRef, fingerprint parser.SourceFingerprint,
) Conversation {
	result := outcome.Result
	session := result.Session
	identity := SourceIdentity{
		Provider:         string(session.Agent),
		SessionID:        session.ID,
		RawSessionID:     session.SourceSessionID,
		SourcePath:       session.File.Path,
		DisplayPath:      source.DisplayPath,
		Project:          session.Project,
		Cwd:              session.Cwd,
		GitBranch:        session.GitBranch,
		GitRemote:        session.GitRemote,
		Machine:          session.Machine,
		SessionKind:      session.SessionKind,
		Entrypoint:       session.Entrypoint,
		ParentSessionID:  session.ParentSessionID,
		RelationshipType: string(session.RelationshipType),
		SourceVersion:    session.SourceVersion,
		Fingerprint:      fingerprint.Hash,
		FileSize:         session.File.Size,
	}
	if identity.Provider == "" {
		identity.Provider = string(source.Provider)
	}
	if session.File.Mtime != 0 {
		identity.FileModified = time.Unix(0, session.File.Mtime)
	}
	if def, ok := parser.AgentByType(parser.AgentType(identity.Provider)); ok {
		identity.Agent = def.DisplayName
	} else if session.AgentLabel != "" {
		// The provider the parse reports has no registry def of its own (a stored agent label such as
		// Freebuff), so there is no registered display name to look up -- and the parse recorded the
		// session's own label, which is the name it belongs to. Dropping it would report a read of a
		// session whose parser named its agent with no agent at all.
		identity.Agent = session.AgentLabel
	}
	if identity.Fingerprint == "" {
		identity.Fingerprint = fingerprint.Key
	}
	messages := make([]Message, 0, len(result.Messages))
	rendersThinkingTrace := readerRendersThinkingTrace(session.Agent)
	for _, parsed := range result.Messages {
		messages = append(messages, messageFromParsed(parsed, rendersThinkingTrace))
	}
	fidelity := Fidelity{
		MalformedLines:     session.MalformedLines,
		Truncated:          session.IsTruncated,
		SourceVersion:      session.SourceVersion,
		TranscriptFidelity: session.TranscriptFidelity,
		ReadFrom:           "source",
		// The provider's own retry state travels with the result it classified: a parse that kept a
		// conversation it cannot fully resolve -- a Codex fork whose parent page is unreadable keeps the
		// copied parent messages until that parent resolves -- returns those messages *and* says the
		// result is not current, so the state is carried beside them rather than dropped with the
		// result's wrapper.
		NeedsRetry:  outcome.DataVersion == parser.DataVersionNeedsRetry,
		RetryReason: outcome.RetryReason,
	}
	// Counted from the messages this read produced rather than from the parse result, so the summary a
	// caller reports and the flags it can see on each result cannot disagree.
	for _, message := range messages {
		for _, result := range message.ToolResults {
			if result.PersistedOutputUnresolved {
				fidelity.UnresolvedToolOutputs++
			}
		}
	}
	// The reader's own answers about the source's line travel with the document where it states them:
	// the branch verdict (the Claude reader's DAG walk against its parseLinear fallback) and whether it
	// joined several transcripts of one sub-agent session into this read. The binding is their one
	// consumer; the projected messages cannot show either (binding.go).
	var branch *BranchRead
	if session.ClaudeLinearParse != nil {
		branch = &BranchRead{
			Resolved: !*session.ClaudeLinearParse,
			Joined:   len(session.ClaudeSubagentSources) > 1,
		}
	}
	return Conversation{
		Source:   identity,
		Messages: messages,
		Fidelity: fidelity,
		Branch:   branch,
	}
}

// messageFromParsed maps one parsed record to the interchange document, carrying the reader's own
// answer about its Content (rendersThinkingTrace, asked once per session because it is a property of the
// reader -- readerRendersThinkingTrace -- and not of the record).
func messageFromParsed(parsed parser.ParsedMessage, rendersThinkingTrace bool) Message {
	message := Message{
		Ordinal:           parsed.Ordinal,
		Role:              string(parsed.Role),
		Content:           parsed.Content,
		Thinking:          parsed.ThinkingText,
		Timestamp:         parsed.Timestamp,
		Model:             parsed.Model,
		IsSystem:          parsed.IsSystem,
		IsSidechain:       parsed.IsSidechain,
		IsCompactBoundary: parsed.IsCompactBoundary,
		SourceSubtype:     parsed.SourceSubtype,
		// The reader that produced Content renders this record's own trace into it (`[Thinking]…[/Thinking]`,
		// a block no dialogue projection covers), and the flag is the read's own answer that Content is not
		// this record's text: where the read answered no projection, such a record's dialogue is not
		// established (dialogueOf). No writer publishes Content as words the source never recorded, and
		// none removes the rendering from it by inference either.
		ContentRendersThinking: rendersThinkingTrace,
		// The provider's own record identity and the record it hangs off, as the inherited reader
		// answered them: a target format that is itself a tree (a Pi session) writes the source's own
		// shape with them instead of a flat chain this build invented. Empty where the provider records
		// neither, which the writers treat as "no relation recorded".
		SourceUUID:       parsed.SourceUUID,
		SourceParentUUID: parsed.SourceParentUUID,
	}
	if parsed.DialogueText != nil {
		message.Dialogue = *parsed.DialogueText
		message.DialogueProjected = true
	}
	for _, call := range parsed.ToolCalls {
		message.ToolCalls = append(message.ToolCalls, ToolCall{
			ToolUseID:         call.ToolUseID,
			Name:              call.ToolName,
			Category:          call.Category,
			InputJSON:         call.InputJSON,
			FilePath:          call.FilePath,
			SkillName:         call.SkillName,
			SubagentSessionID: call.SubagentSessionID,
		})
		// A provider that records a call's outcome as events on the call rather than as a message of
		// its own -- Codex's function_call_output, a subagent's terminal status -- keeps that outcome
		// there, and an archive read of the same session shows the same rows. Carrying them is what
		// keeps a source read from being the narrower of the two. Their content is text the provider
		// already decided (the parse decodes it where it presents it), not a JSON field to decode.
		for _, event := range call.ResultEvents {
			message.ToolResults = append(message.ToolResults, ToolResult{
				ToolUseID:      event.ToolUseID,
				Status:         event.Status,
				Source:         event.Source,
				Timestamp:      event.Timestamp,
				ContentRaw:     event.Content,
				ContentSize:    len(event.Content),
				ContentDecoded: true,
			})
		}
	}
	for _, result := range parsed.ToolResults {
		message.ToolResults = append(message.ToolResults, ToolResult{
			ToolUseID:                 result.ToolUseID,
			Status:                    result.Status,
			Source:                    result.Source,
			ContentRaw:                result.ContentRaw,
			ContentSize:               result.ContentLength,
			PersistedOutputUnresolved: result.PersistedOutputUnresolved,
			// A result block recorded inside this message was recorded on it: the reader answers one
			// instant per record, so the message's own timestamp is the instant of the record the
			// result stands on (ParsedToolResult carries none of its own).
			Timestamp: parsed.Timestamp,
		})
	}
	return message
}

// parseTime reads a session-row timestamp. The archive's timestamp columns hold more than one layout
// -- internal/db/analytics.go lists RFC 3339, RFC 3339Nano and two space-separated legacy forms, and
// parseArchiveTimestamp accepts the message-row spellings -- so this strict reader accepts RFC 3339
// only and reports anything else as the zero time instead of guessing.
func parseTime(value *string) time.Time {
	if value == nil || *value == "" {
		return time.Time{}
	}
	parsed, err := time.Parse(time.RFC3339, *value)
	if err != nil {
		return time.Time{}
	}
	return parsed
}
