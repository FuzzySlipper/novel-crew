package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"gopkg.in/yaml.v3"

	"novel-crew/internal/model"
	"novel-crew/internal/runconfig"
	"novel-crew/prompts"
)

// CouncilMember configures one participant (or shepherd) in an editorial council.
type CouncilMember struct {
	Name     string            `yaml:"name" json:"name"`
	Runner   string            `yaml:"runner" json:"runner"`
	Model    string            `yaml:"model,omitempty" json:"model,omitempty"`
	Settings map[string]string `yaml:"settings,omitempty" json:"settings,omitempty"`
	Prompt   string            `yaml:"prompt,omitempty" json:"prompt,omitempty"`
}

// CouncilConfig is the YAML configuration for novelist council.
type CouncilConfig struct {
	Rounds   int             `yaml:"rounds,omitempty" json:"rounds"`
	Scene    string          `yaml:"scene,omitempty" json:"scene,omitempty"`
	Runs     []string        `yaml:"runs,omitempty" json:"runs,omitempty"`
	Pages    []string        `yaml:"pages,omitempty" json:"pages,omitempty"`
	Files    []string        `yaml:"files,omitempty" json:"files,omitempty"`
	Topic    string          `yaml:"topic,omitempty" json:"topic,omitempty"`
	Members  []CouncilMember `yaml:"members" json:"members"`
	Shepherd CouncilMember   `yaml:"shepherd" json:"shepherd"`
}

// ParseCouncilConfig parses and validates a council YAML configuration.
func ParseCouncilConfig(data []byte) (CouncilConfig, error) {
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	var cfg CouncilConfig
	if err := dec.Decode(&cfg); err != nil {
		return CouncilConfig{}, fmt.Errorf("council config: %w", err)
	}
	if cfg.Rounds == 0 {
		cfg.Rounds = 2
	}
	if cfg.Rounds < 1 || cfg.Rounds > 3 {
		return CouncilConfig{}, fmt.Errorf("council config: rounds must be between 1 and 3, not %d", cfg.Rounds)
	}
	if len(cfg.Members) == 0 {
		return CouncilConfig{}, errors.New("council config: at least one member is required")
	}
	seen := map[string]bool{}
	for i := range cfg.Members {
		m := &cfg.Members[i]
		if m.Name == "" {
			return CouncilConfig{}, fmt.Errorf("council config: member %d needs a name", i+1)
		}
		if seen[m.Name] {
			return CouncilConfig{}, fmt.Errorf("council config: duplicate member name %q", m.Name)
		}
		seen[m.Name] = true
		if !runconfig.Runners[m.Runner] {
			return CouncilConfig{}, fmt.Errorf("council config: member %q runner %q is unknown", m.Name, m.Runner)
		}
		if m.Prompt == "" {
			m.Prompt = "council/member/v1"
		}
	}
	if cfg.Shepherd.Runner == "" {
		return CouncilConfig{}, errors.New("council config: shepherd runner is required")
	}
	if !runconfig.Runners[cfg.Shepherd.Runner] {
		return CouncilConfig{}, fmt.Errorf("council config: shepherd runner %q is unknown", cfg.Shepherd.Runner)
	}
	if cfg.Shepherd.Name == "" {
		cfg.Shepherd.Name = "shepherd"
	}
	if cfg.Shepherd.Prompt == "" {
		cfg.Shepherd.Prompt = "council/shepherd/v1"
	}
	return cfg, nil
}

// CouncilDraft maps an anonymized draft label ("Draft A") to its real run.
type CouncilDraft struct {
	Label  string `yaml:"label" json:"label"`
	Run    string `yaml:"run" json:"run"`
	Writer string `yaml:"writer" json:"writer"`
}

// CouncilTurn is one member's response in one round.
type CouncilTurn struct {
	Round      int         `json:"round"`
	Member     string      `json:"member"`
	Runner     string      `json:"runner"`
	Model      string      `json:"model"`
	Text       string      `json:"text"`
	Usage      model.Usage `json:"usage"`
	DurationMS int64       `json:"duration_ms"`
	Error      string      `json:"error,omitempty"`
}

// CouncilResult is the outcome of novelist council.
type CouncilResult struct {
	ID         string         `json:"id"`
	Book       string         `json:"book"`
	Scene      string         `json:"scene,omitempty"`
	Topic      string         `json:"topic,omitempty"`
	Rounds     int            `json:"rounds"`
	Drafts     []CouncilDraft `json:"drafts,omitempty"`
	Turns      []CouncilTurn  `json:"turns"`
	Decision   CouncilTurn    `json:"decision"`
	Transcript string         `json:"-"`
	Path       string         `json:"path"`
	CostUSD    *float64       `json:"cost_usd"`
}

// Council runs a multi-round editorial council (blind Round 1, cross-critique
// Round 2..N, then Shepherd decision) and stores the brief, transcript and
// usage under <store>/councils/<id>/.
func (s *Service) Council(ctx context.Context, bookName string, cfg CouncilConfig) (CouncilResult, error) {
	book, err := s.storeOf(bookName)
	if err != nil {
		return CouncilResult{}, err
	}
	if s.deps.Runners == nil {
		return CouncilResult{}, errors.New("no model runners configured")
	}
	store := s.deps.Books(book)

	// Load prompts and runners upfront so config errors fail before calling models.
	type prepared struct {
		member CouncilMember
		runner model.Runner
		system string
	}
	members := make([]prepared, len(cfg.Members))
	for i, m := range cfg.Members {
		r, err := s.deps.Runners(m.Runner)
		if err != nil {
			return CouncilResult{}, fmt.Errorf("member %s: %w", m.Name, err)
		}
		sys, _, err := prompts.Get(m.Prompt)
		if err != nil {
			return CouncilResult{}, fmt.Errorf("member %s: %w", m.Name, err)
		}
		members[i] = prepared{member: m, runner: r, system: sys}
	}
	shRunner, err := s.deps.Runners(cfg.Shepherd.Runner)
	if err != nil {
		return CouncilResult{}, fmt.Errorf("shepherd: %w", err)
	}
	shSystem, _, err := prompts.Get(cfg.Shepherd.Prompt)
	if err != nil {
		return CouncilResult{}, fmt.Errorf("shepherd: %w", err)
	}

	// Build the brief from optional topic + pages + files + scene packet + anonymized run drafts.
	brief, drafts, err := s.buildCouncilBrief(ctx, store, bookName, cfg)
	if err != nil {
		return CouncilResult{}, err
	}

	// Allocate next council ID: YYYYMMDD-N under councils/.
	now := s.deps.Clock().UTC()
	date := now.Format("20060102")
	existing, _ := listCouncilIDs(store)
	seenID := map[string]bool{}
	for _, name := range existing {
		seenID[name] = true
	}
	var id string
	for n := 1; ; n++ {
		cand := fmt.Sprintf("%s-%d", date, n)
		if !seenID[cand] {
			id = cand
			break
		}
	}
	prefix := "councils/" + id + "/"

	ctx, op, owned := s.begin(ctx, book, "council", "", fmt.Sprintf("running %d-round council %s", cfg.Rounds, id))
	meta := struct {
		ID      string         `yaml:"id"`
		Book    string         `yaml:"book"`
		Created string         `yaml:"created"`
		Drafts  []CouncilDraft `yaml:"drafts,omitempty"`
		Config  CouncilConfig  `yaml:"config"`
	}{ID: id, Book: bookName, Created: now.Format(time.RFC3339), Drafts: drafts, Config: cfg}
	metaBytes, _ := yaml.Marshal(meta)
	if err := store.WriteFile(prefix+"council.yml", metaBytes); err != nil {
		return CouncilResult{}, op.end(ctx, owned, "", err, "")
	}
	if err := store.WriteFile(prefix+"brief.md", []byte(brief)); err != nil {
		return CouncilResult{}, op.end(ctx, owned, "", err, "")
	}

	res := CouncilResult{
		ID:     id,
		Book:   bookName,
		Scene:  cfg.Scene,
		Topic:  cfg.Topic,
		Rounds: cfg.Rounds,
		Drafts: drafts,
	}

	var usageBuf bytes.Buffer
	recordUsage := func(t CouncilTurn) {
		line := usageLine{
			Time:       s.deps.Clock().UTC().Format(time.RFC3339),
			Role:       fmt.Sprintf("council/r%d/%s", t.Round, t.Member),
			Scene:      cfg.Scene,
			Attempt:    1,
			Runner:     t.Runner,
			Usage:      t.Usage,
			DurationMS: t.DurationMS,
			OK:         t.Error == "",
			Error:      t.Error,
		}
		if t.Round == 0 {
			line.Role = "council/shepherd/" + t.Member
		}
		if line.Usage.Model == "" {
			line.Usage.Model = t.Model
		}
		b, _ := json.Marshal(line)
		usageBuf.Write(b)
		usageBuf.WriteByte('\n')
	}

	// Execute rounds 1..N; members run in parallel within each round.
	var history []CouncilTurn
	for round := 1; round <= cfg.Rounds; round++ {
		roundTurns := make([]CouncilTurn, len(members))
		var wg sync.WaitGroup
		for i, pm := range members {
			wg.Add(1)
			go func(idx int, p prepared) {
				defer wg.Done()
				prompt := councilMemberPrompt(brief, round, p.member.Name, history)
				start := s.deps.Clock()
				resp, rerr := p.runner.Run(ctx, model.Request{
					System:   p.system,
					Prompt:   prompt,
					Model:    p.member.Model,
					Settings: p.member.Settings,
				})
				dur := s.deps.Clock().Sub(start).Milliseconds()
				turn := CouncilTurn{
					Round:      round,
					Member:     p.member.Name,
					Runner:     p.member.Runner,
					Model:      p.member.Model,
					Text:       strings.TrimSpace(resp.Text),
					Usage:      resp.Usage,
					DurationMS: dur,
				}
				if rerr != nil {
					turn.Error = rerr.Error()
				}
				roundTurns[idx] = turn
			}(i, pm)
		}
		wg.Wait()
		for _, t := range roundTurns {
			recordUsage(t)
			history = append(history, t)
		}
		res.Turns = history
	}

	// Shepherd makes the final call.
	shStart := s.deps.Clock()
	shPrompt := councilShepherdPrompt(brief, history)
	shResp, shErr := shRunner.Run(ctx, model.Request{
		System:   shSystem,
		Prompt:   shPrompt,
		Model:    cfg.Shepherd.Model,
		Settings: cfg.Shepherd.Settings,
	})
	shDur := s.deps.Clock().Sub(shStart).Milliseconds()
	decision := CouncilTurn{
		Round:      0,
		Member:     cfg.Shepherd.Name,
		Runner:     cfg.Shepherd.Runner,
		Model:      cfg.Shepherd.Model,
		Text:       strings.TrimSpace(shResp.Text),
		Usage:      shResp.Usage,
		DurationMS: shDur,
	}
	if shErr != nil {
		decision.Error = shErr.Error()
	}
	recordUsage(decision)
	res.Decision = decision

	// Compute total cost if all calls reported cost.
	allCosts, total := true, 0.0
	for _, t := range append(append([]CouncilTurn(nil), res.Turns...), res.Decision) {
		if t.Usage.CostUSD == nil {
			allCosts = false
		} else {
			total += *t.Usage.CostUSD
		}
	}
	if allCosts {
		res.CostUSD = &total
	}

	res.Transcript = renderCouncilTranscript(res, cfg)
	if err := store.WriteFile(prefix+"usage.jsonl", usageBuf.Bytes()); err != nil {
		return res, op.end(ctx, owned, "", err, "")
	}
	if err := store.WriteFile(prefix+"transcript.md", []byte(res.Transcript)); err != nil {
		return res, op.end(ctx, owned, "", err, "")
	}
	res.Path = store.FilePath(prefix + "transcript.md")
	if shErr != nil {
		return res, op.end(ctx, owned, "", fmt.Errorf("shepherd failed: %w", shErr), "")
	}
	return res, op.end(ctx, owned, "", nil, fmt.Sprintf("Finished %d-round council %s (%d members)", cfg.Rounds, id, len(cfg.Members)))
}

func (s *Service) buildCouncilBrief(ctx context.Context, store interface {
	ReadRun(id, rel string) ([]byte, error)
}, bookName string, cfg CouncilConfig) (string, []CouncilDraft, error) {
	if cfg.Topic == "" && len(cfg.Pages) == 0 && len(cfg.Files) == 0 && (cfg.Scene == "" || len(cfg.Runs) == 0) {
		return "", nil, &UsageError{"council needs a topic, --pages, --files, or --scene with --runs"}
	}
	var b strings.Builder
	fmt.Fprintf(&b, "# Editorial Council Brief — %s\n\n", bookName)
	if cfg.Topic != "" {
		b.WriteString("## Topic / Question\n\n")
		b.WriteString(strings.TrimSpace(cfg.Topic) + "\n\n")
	}
	if len(cfg.Pages) > 0 {
		res, err := s.lint(ctx, bookName, "HEAD")
		if err != nil {
			return "", nil, err
		}
		byID := map[string]struct{ title, path, body string }{}
		for _, p := range res.Book.Pages {
			byID[p.ID] = struct{ title, path, body string }{p.Title, p.Path, p.Body}
		}
		for _, id := range cfg.Pages {
			p, ok := byID[id]
			if !ok {
				return "", nil, &UsageError{fmt.Sprintf("council page %q not found in canon", id)}
			}
			fmt.Fprintf(&b, "## Canon Page: %s (`%s`, `%s`)\n\n%s\n\n", p.title, id, p.path, strings.TrimSpace(p.body))
		}
	}
	for _, path := range cfg.Files {
		data, err := os.ReadFile(path)
		if err != nil {
			return "", nil, fmt.Errorf("read council file %q: %w", path, err)
		}
		fmt.Fprintf(&b, "## Document: %s\n\n%s\n\n", filepath.Base(path), strings.TrimSpace(string(data)))
	}
	var drafts []CouncilDraft
	if cfg.Scene != "" && len(cfg.Runs) > 0 {
		// Load packet from the first run.
		pkt, err := store.ReadRun(cfg.Runs[0], "packets/"+cfg.Scene+".md")
		if err != nil {
			return "", nil, fmt.Errorf("read packet for %s from run %s: %w", cfg.Scene, cfg.Runs[0], err)
		}
		fmt.Fprintf(&b, "## Scene Packet (`%s`)\n\n%s\n\n", cfg.Scene, strings.TrimSpace(string(pkt)))
		for i, runID := range cfg.Runs {
			prose, err := store.ReadRun(runID, "prose/"+cfg.Scene+".md")
			if err != nil {
				return "", nil, fmt.Errorf("read prose for %s from run %s: %w", cfg.Scene, runID, err)
			}
			label := fmt.Sprintf("Draft %c", 'A'+i)
			writerDesc := runID
			if raw, rerr := store.ReadRun(runID, "run.yml"); rerr == nil {
				if rc, perr := runconfig.Parse(raw); perr == nil {
					writerDesc = fmt.Sprintf("%s %s (%s)", rc.Roles.Writer.Runner, rc.Roles.Writer.Model, rc.Roles.Writer.Prompt)
				}
			}
			drafts = append(drafts, CouncilDraft{Label: label, Run: runID, Writer: writerDesc})
			fmt.Fprintf(&b, "## %s\n\n%s\n\n", label, strings.TrimSpace(string(prose)))
		}
	}
	return b.String(), drafts, nil
}

func councilMemberPrompt(brief string, round int, memberName string, history []CouncilTurn) string {
	var b strings.Builder
	b.WriteString(brief)
	if round == 1 {
		fmt.Fprintf(&b, "\n---\n\nYou are **%s**. This is **Round 1 (blind)** — you have not seen any other member's response. Give your unvarnished take.\n", memberName)
		return b.String()
	}
	b.WriteString("\n---\n\n## Earlier Council Rounds\n\n")
	for _, t := range history {
		fmt.Fprintf(&b, "### Round %d — %s\n\n", t.Round, t.Member)
		if t.Error != "" {
			fmt.Fprintf(&b, "_(call failed: %s)_\n\n", t.Error)
		} else {
			b.WriteString(t.Text + "\n\n")
		}
	}
	fmt.Fprintf(&b, "---\n\nYou are **%s**. This is **Round %d (cross-critique)**. React to the other members' takes: push back where you disagree, concede only where someone earned it with text evidence, note anything another member caught that you missed, and give your sharpened recommendation for the shepherd.\n", memberName, round)
	return b.String()
}

func councilShepherdPrompt(brief string, history []CouncilTurn) string {
	var b strings.Builder
	b.WriteString(brief)
	b.WriteString("\n---\n\n## Council Transcript\n\n")
	for _, t := range history {
		fmt.Fprintf(&b, "### Round %d — %s\n\n", t.Round, t.Member)
		if t.Error != "" {
			fmt.Fprintf(&b, "_(call failed: %s)_\n\n", t.Error)
		} else {
			b.WriteString(t.Text + "\n\n")
		}
	}
	b.WriteString("---\n\nYou are the **orchestrating shepherd**. Make the final editorial call.\n")
	return b.String()
}

func renderCouncilTranscript(res CouncilResult, cfg CouncilConfig) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# Editorial Council %s — %s\n\n", res.ID, res.Book)
	if res.Scene != "" {
		fmt.Fprintf(&b, "- **Scene:** `%s`\n", res.Scene)
	}
	fmt.Fprintf(&b, "- **Rounds:** %d (+ Shepherd)\n", res.Rounds)
	if len(res.Drafts) > 0 {
		b.WriteString("- **Drafts (anonymized during debate):**\n")
		for _, d := range res.Drafts {
			fmt.Fprintf(&b, "  - **%s:** run `%s` — %s\n", d.Label, d.Run, d.Writer)
		}
	}
	b.WriteString("- **Members:** ")
	names := make([]string, len(cfg.Members))
	for i, m := range cfg.Members {
		names[i] = fmt.Sprintf("%s (%s %s)", m.Name, m.Runner, m.Model)
	}
	b.WriteString(strings.Join(names, ", ") + "\n")
	fmt.Fprintf(&b, "- **Shepherd:** %s (%s %s)\n", cfg.Shepherd.Name, cfg.Shepherd.Runner, cfg.Shepherd.Model)
	if res.Topic != "" {
		fmt.Fprintf(&b, "\n## Topic\n\n%s\n", strings.TrimSpace(res.Topic))
	}

	for round := 1; round <= res.Rounds; round++ {
		if round == 1 {
			b.WriteString("\n## Round 1 (Blind)\n")
		} else {
			fmt.Fprintf(&b, "\n## Round %d (Cross-Critique)\n", round)
		}
		for _, t := range res.Turns {
			if t.Round != round {
				continue
			}
			fmt.Fprintf(&b, "\n### %s (`%s %s`, %.1fs)\n\n", t.Member, t.Runner, t.Model, float64(t.DurationMS)/1000.0)
			if t.Error != "" {
				fmt.Fprintf(&b, "_Failed: %s_\n", t.Error)
			} else {
				b.WriteString(t.Text + "\n")
			}
		}
	}

	fmt.Fprintf(&b, "\n## Shepherd Decision — %s (`%s %s`, %.1fs)\n\n", res.Decision.Member, res.Decision.Runner, res.Decision.Model, float64(res.Decision.DurationMS)/1000.0)
	if res.Decision.Error != "" {
		fmt.Fprintf(&b, "_Failed: %s_\n", res.Decision.Error)
	} else {
		b.WriteString(res.Decision.Text + "\n")
	}

	b.WriteString("\n## Cost and Tokens\n\n| Role | Runner / Model | Input | Output | Duration | Cost |\n| --- | --- | ---: | ---: | ---: | ---: |\n")
	all := append(append([]CouncilTurn(nil), res.Turns...), res.Decision)
	for _, t := range all {
		role := fmt.Sprintf("R%d %s", t.Round, t.Member)
		if t.Round == 0 {
			role = "Shepherd (" + t.Member + ")"
		}
		cost := "unknown"
		if t.Usage.CostUSD != nil {
			cost = fmt.Sprintf("$%.4f", *t.Usage.CostUSD)
		}
		fmt.Fprintf(&b, "| %s | %s %s | %d | %d | %.1fs | %s |\n",
			role, t.Runner, t.Model, t.Usage.InputTokens, t.Usage.OutputTokens, float64(t.DurationMS)/1000.0, cost)
	}
	if res.CostUSD != nil {
		fmt.Fprintf(&b, "\n**Total cost:** $%.4f\n", *res.CostUSD)
	}
	return b.String()
}
