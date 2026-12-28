package app

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"log/slog"
	randv2 "math/rand/v2"
	"regexp"
	"strings"
	"sync"
	"time"

	"middlemanagement/examples"
	"middlemanagement/internal/behavior"
	"middlemanagement/internal/config"
	promptctx "middlemanagement/internal/context"
	"middlemanagement/internal/inference"
	"middlemanagement/internal/metrics"
	"middlemanagement/internal/personality"
	"middlemanagement/internal/storage"
	"middlemanagement/prompts"
)

type Input struct {
	Chat, User                  int64
	Name, Text, Command, Origin string
	ReplyText                   string
	Admin, Group, Ambient       bool
}
type Reply struct {
	Text                     string
	strategy                 behavior.Strategy
	generated, fulfillReport bool
	input                    string
}
type Manager struct {
	cfg      config.Config
	db       *storage.Store
	infer    inference.Provider
	examples []examples.Example
	loc      *time.Location
	log      *slog.Logger
	mu       sync.Mutex
	resets   map[[2]int64]confirmation
}
type confirmation struct {
	code  string
	until time.Time
}

func New(cfg config.Config, db *storage.Store, provider inference.Provider, log *slog.Logger) (*Manager, error) {
	all, err := examples.Load()
	if err != nil {
		return nil, err
	}
	loc, err := time.LoadLocation(cfg.Scheduler.Timezone)
	if err != nil {
		return nil, err
	}
	b := cfg.Budget
	_, err = promptctx.Build(b, cfg.Inference.MaxTokens, promptctx.Input{System: prompts.Manager, Direction: "Performance direction", Current: "Test"})
	if err != nil {
		return nil, err
	}
	return &Manager{cfg, db, provider, all, loc, log, sync.Mutex{}, make(map[[2]int64]confirmation)}, nil
}

var public = []string{"start", "help", "status", "carm", "standup", "report", "kpi", "excuse", "meeting", "promises", "review", "memory", "forgetme", "lang", "1on1", "retro", "praise"}
var admin = []string{"pause", "resume", "reset", "config", "schedule", "debug"}

func isCommand(cmd string, commands []string) bool {
	for _, c := range commands {
		if c == cmd {
			return true
		}
	}
	return false
}
func Supported(cmd string) bool { return isCommand(cmd, public) || isCommand(cmd, admin) }
func ParseCommand(text string) (name, target, args string) {
	text = strings.TrimSpace(text)
	if !strings.HasPrefix(text, "/") {
		return
	}
	end := strings.IndexAny(text, " \t\r\n")
	if end < 0 {
		end = len(text)
	}
	name, target, _ = strings.Cut(strings.ToLower(text[1:end]), "@")
	return name, target, strings.TrimSpace(text[end:])
}

var dutch = regexp.MustCompile(`\b(ik|je|jij|wij|jullie|kun|heb|hebben|heeft|het|een|geen|deze|dit|graag|hoe|wat|waarom|wanneer|moet|moeten|wordt|even|kan|klaar|overleg|goedemorgen|hoi|dank|bedankt|salaris|beschikbaar|productie|groetjes|alsjeblieft|beloofd|vertraging|afgerond|gelukt|precies|dan|eindelijk|af|maar|ook|nu|wel|al|nog|rot op|kutbot)\b`)
var english = regexp.MustCompile(`\b(i|you|you're|we|the|are|is|it|with|for|do|does|done|then|now|yet|finally|from|by|my|your|our|their|has|have|this|that|could|can|what|when|please|how|thanks|hello|fuck off|shut up)\b`)
var stakeholderTerms = regexp.MustCompile(`(?i)\b(stakeholders?|belanghebbenden?)\b`)
var topicFollowUp = regexp.MustCompile(`(?i)^\s*(?:@[\pL\pN_]+[\s,:]+)?(?:en (?:dan|nu|daarna)|hoezo|wat bedoel je|hoe zit het daarmee|is dat (?:nu |al )?(?:klaar|opgelost)|and (?:then|now|after that)|what do you mean|what about that|is (?:that|it) (?:fixed|done) yet)\s*[?!.]*\s*$`)
var project = regexp.MustCompile(`(?i)\b(project|own|owns|owner|responsible|assigned|ownership|verantwoordelijk|eigenaar|toegewezen)\b`)
var carmCompleted = regexp.MustCompile(`(?i)\bcarm\s+(?:is|was|has been|is nu|is eindelijk)\s+(?:done|complete[ds]?|finished|afgerond|klaar|af)\b|\bcarm\s*(?:=|stands for\b|staat voor\b)`)

func Language(text, prior string) string {
	if lang, clear := LanguageClear(text); clear {
		return lang
	}
	if prior == "en" {
		return "en"
	}
	return "nl"
}

// LanguageClear reports a language only when one clearly wins the stopword
// count; short replies without stopwords are a tie, not a Dutch reply.
func LanguageClear(text string) (string, bool) {
	nl, en := len(dutch.FindAllString(strings.ToLower(text), -1)), len(english.FindAllString(strings.ToLower(text), -1))
	if nl > en {
		return "nl", true
	}
	if en > nl {
		return "en", true
	}
	return "", false
}
func Local(lang, en, nl string) string {
	if lang == "nl" {
		return nl
	}
	return en
}
func (m *Manager) Availability(now time.Time) string { return behavior.Availability(now.In(m.loc)) }
func (m *Manager) Delay(text string) time.Duration {
	p := m.cfg.Response
	fraction := randv2.Float64()
	switch behavior.Situation(text) {
	case "achievement":
		fraction *= .25
	case "incident":
		fraction = .65 + .35*fraction
	default:
		if m.Availability(time.Now()) != "AVAILABLE" {
			fraction = .45 + .55*fraction
		}
	}
	return time.Duration(p.MinMS+int(fraction*float64(p.MaxMS-p.MinMS))) * time.Millisecond
}
func (m *Manager) Handle(ctx context.Context, in Input) (Reply, error) {
	chat, err := m.db.Chat(ctx, in.Chat)
	if err != nil {
		return Reply{}, err
	}
	lang := Language(in.Text, chat.Language)
	msg := func(en, nl string) (Reply, error) { return Reply{Text: Local(lang, en, nl)}, nil }
	if in.Command != "" && !Supported(in.Command) {
		return Reply{}, nil
	}
	if isCommand(in.Command, admin) && !in.Admin {
		return msg("Only a bot administrator can do that.", "Alleen een botbeheerder kan dat doen.")
	}
	switch in.Command {
	case "start":
		return msg("Hi, I'm MiddleManagement, a fictional AI parody manager. Send me an update or use /help.", "Hoi, ik ben MiddleManagement, een fictieve AI-parodiemanager. Stuur me een update of gebruik /help.")
	case "help":
		help := Local(lang, "Reply to me or mention me in a group. /forgetme clears your stored memories in this chat.", "Antwoord op mij of noem me in een groep. /forgetme wist je opgeslagen herinneringen in deze chat.")
		help += "\n/" + strings.Join(public, " /")
		if in.Admin {
			help += "\n/" + strings.Join(admin, " /")
		}
		return Reply{Text: help}, nil
	case "status":
		labels := map[string]string{"AVAILABLE": "Beschikbaar", "IN_MEETING": "In overleg", "WORKING_ON_CARM": "Bezig met CARM", "LUNCH": "Lunch", "STRATEGIC_PLANNING": "Strategische planning", "FOCUS_TIME": "Focusblok", "OUT_OF_OFFICE": "Afwezig", "CATCHING_UP_ON_EMAILS": "E-mail bijwerken"}
		state := m.Availability(time.Now())
		return msg("Status: "+strings.ReplaceAll(state, "_", " "), "Status: "+labels[state])
	case "kpi":
		counts, err := m.db.Counts(ctx, in.Chat)
		return Reply{Text: metrics.Dashboard(counts, lang)}, err
	case "memory":
		records, err := m.db.Personal(ctx, in.Chat, in.User, 6)
		if err != nil {
			return Reply{}, err
		}
		if len(records) == 0 {
			return msg("I don't have any notes about you here yet.", "Ik heb hier nog geen notities over je.")
		}
		lines := []string{Local(lang, "My notes about you in this chat", "Mijn notities over jou in deze chat")}
		seen := make(map[string]bool)
		for _, r := range records {
			if r.Kind != "summary" && !seen[r.Body] {
				lines = append(lines, "• "+promptctx.Cut(r.Body, 220))
				seen[r.Body] = true
			}
		}
		return Reply{Text: strings.Join(lines, "\n")}, nil
	case "forgetme":
		if err = m.db.Forget(ctx, in.Chat, in.User); err != nil {
			return Reply{}, err
		}
		return msg("I've cleared your stored memories for this chat.", "Ik heb je opgeslagen herinneringen in deze chat gewist.")
	case "promises":
		promises, err := m.db.Promises(ctx, in.Chat)
		if err != nil {
			return Reply{}, err
		}
		if len(promises) == 0 {
			return msg("Nothing outstanding in my notes.", "Volgens mijn notities staat er niets open.")
		}
		lines := make([]string, 0, len(promises))
		for _, p := range promises {
			line := "• " + promptctx.Cut(p.Body, 240)
			if days := int(time.Since(p.At).Hours() / 24); days >= 1 {
				line += Local(lang, fmt.Sprintf(" — %d days open", days), fmt.Sprintf(" — %d dagen open", days))
			}
			lines = append(lines, line)
		}
		return Reply{Text: Local(lang, "Outstanding commitments", "Openstaande toezeggingen") + "\n" + strings.Join(lines, "\n")}, nil
	case "lang":
		var chosen string
		switch strings.ToLower(strings.TrimSpace(in.Text)) {
		case "en", "english":
			chosen = "en"
		case "nl", "dutch", "nederlands":
			chosen = "nl"
		default:
			return msg("Use /lang en or /lang nl.", "Gebruik /lang en of /lang nl.")
		}
		chat.Language, chat.LanguageLocked = chosen, true
		if err = m.db.SetChat(ctx, chat); err != nil {
			return Reply{}, err
		}
		return Reply{Text: Local(chosen, "Language set to English for this chat.", "Taal voor deze chat ingesteld op Nederlands.")}, nil
	case "pause", "resume":
		chat.Paused = in.Command == "pause"
		if err = m.db.SetChat(ctx, chat); err != nil {
			return Reply{}, err
		}
		if chat.Paused {
			return msg("Manager replies paused here.", "Managerreacties zijn hier gepauzeerd.")
		}
		return msg("Manager replies resumed here.", "Managerreacties zijn hier hervat.")
	case "config":
		return Reply{Text: fmt.Sprintf("Model: %s\nContext: %d\nOutput: %d\nInference concurrency: %d\nScheduler available: %t\nAmbient rate: %d%%", m.cfg.Inference.Model, m.cfg.Budget.Context, m.cfg.Inference.MaxTokens, m.cfg.Inference.Concurrency, m.cfg.Scheduler.Enabled, m.cfg.Telegram.AmbientPercent)}, nil
	case "debug":
		return Reply{Text: fmt.Sprintf("Chat: %d\nPaused: %t\nProactive: %t\nLanguage: %s\nAvailability: %s", in.Chat, chat.Paused, chat.Proactive, lang, m.Availability(time.Now()))}, nil
	case "schedule":
		switch strings.ToLower(in.Text) {
		case "on", "off":
			if strings.EqualFold(in.Text, "on") && !m.cfg.Scheduler.Enabled {
				return msg("The scheduler is disabled in server configuration.", "De planner is uitgeschakeld in de serverconfiguratie.")
			}
			chat.Proactive = strings.EqualFold(in.Text, "on")
			if chat.Proactive {
				chat.Language = lang
			}
			if err = m.db.SetChat(ctx, chat); err != nil {
				return Reply{}, err
			}
		case "":
		default:
			return msg("Use /schedule on or /schedule off.", "Gebruik /schedule on of /schedule off.")
		}
		return Reply{Text: fmt.Sprintf("Proactive: %t · Scheduler: %t · %s", chat.Proactive, m.cfg.Scheduler.Enabled, m.loc)}, nil
	case "reset":
		return m.reset(ctx, in, lang)
	}
	if chat.Paused {
		return Reply{}, nil
	}
	if in.Command == "" && strings.TrimSpace(in.Text) == "" {
		return Reply{}, nil
	}
	if in.Command == "standup" {
		return msg("Quick stand-up. What are you focusing on today, and is anything blocked?", "Korte stand-up. Waar werk je vandaag aan en zijn er blokkades?")
	}
	return m.generate(ctx, in, lang, "", "")
}

func (m *Manager) reset(ctx context.Context, in Input, lang string) (Reply, error) {
	key := [2]int64{in.Chat, in.User}
	m.mu.Lock()
	now := time.Now()
	for k, v := range m.resets {
		if !v.until.After(now) {
			delete(m.resets, k)
		}
	}
	existing := m.resets[key]
	if existing.code != "" && in.Text == existing.code {
		delete(m.resets, key)
		m.mu.Unlock()
		if err := m.db.Reset(ctx, in.Chat); err != nil {
			return Reply{}, err
		}
		return Reply{Text: Local(lang, "Chat memory, KPIs and settings cleared.", "Chatgeheugen, KPI’s en instellingen gewist.")}, nil
	}
	code := rand.Text()[:10]
	m.resets[key] = confirmation{code, now.Add(2 * time.Minute)}
	m.mu.Unlock()
	return Reply{Text: Local(lang, "This clears this chat's memories, KPIs and settings. Confirm within two minutes with /reset ", "Dit wist het geheugen, de KPI’s en de instellingen van deze chat. Bevestig binnen twee minuten met /reset ") + code}, nil
}

func (m *Manager) Scheduled(ctx context.Context, chat storage.Chat, group bool, direction, kind string) (Reply, error) {
	return m.generate(ctx, Input{Chat: chat.ID, Group: group, Origin: "schedule", Command: "scheduled"}, Language("", chat.Language), direction, kind)
}

func (m *Manager) generate(ctx context.Context, in Input, lang, direction, kind string) (Reply, error) {
	state := m.Availability(time.Now())
	situation := behavior.Situation(in.Text)
	input := promptctx.Cut(strings.TrimSpace(in.Text), 3000)
	current := input
	var strategy behavior.Strategy
	var acceptRecommendation bool
	switch in.Command {
	case "carm":
		strategy = behavior.CARM
		kind = "carm"
		current = "Give a brief CARM progress update."
	case "report":
		strategy = behavior.Credit
		kind = "achievement"
		current = "Write a brief management update grounded in actual reported achievements."
	case "review":
		strategy = behavior.Encourage
		current = "Give the requesting employee a brief performance review based only on their own messages or notes."
	case "1on1":
		strategy = behavior.Encourage
		current = "Hold a brief 1:1 check-in with the requesting employee, based only on their own messages or notes."
	case "praise":
		strategy = behavior.Credit
		kind = "achievement"
		current = "Praise the requesting employee briefly, implying you set the direction."
	case "retro":
		strategy = behavior.Blame
		kind = "achievement"
		current = "Run a brief retrospective: credit the work, blame dependencies, and propose one action for someone else."
	case "meeting":
		strategy = behavior.Meeting
		current = "Propose an unnecessary meeting with a very short agenda."
	case "excuse":
		strategy = behavior.Busy
		current = "Give a plausible excuse for being unavailable."
	case "scheduled":
		current = direction
	default:
		if !in.Ambient && behavior.ShouldPushBack(input) {
			strategy = behavior.PushBack
			break
		}
		last, err := m.db.Strategies(ctx, in.Chat)
		if err != nil {
			return Reply{}, err
		}
		recent := make([]behavior.Strategy, 0, len(last))
		for _, v := range last {
			recent = append(recent, behavior.Strategy(v))
		}
		strategy = behavior.Select(m.cfg.Personality, m.cfg.CARM.Frequency, input, state, recent, nil)
		acceptRecommendation = strategy == behavior.Approve && behavior.AcceptRecommendation(input, recent)
	}
	if in.Command != "" && input != "" {
		current += " Topic: " + input
	}
	var mem, history []storage.Memory
	var err error
	if in.Command == "review" || in.Command == "1on1" {
		mem, err = m.db.Personal(ctx, in.Chat, in.User, 9)
	} else if strategy == behavior.Backtrack {
		if in.ReplyText == "" {
			history, err = m.db.Recent(ctx, in.Chat, 14)
		}
	} else if strategy != behavior.SmallTalk && strategy != behavior.Acknowledge {
		if in.Command == "" {
			history, err = m.db.Recent(ctx, in.Chat, 14)
			if err != nil {
				return Reply{}, err
			}
		}
		mem, err = m.db.Retrieve(ctx, in.Chat, promptctx.Words(input), kind, 9)
	}
	if err != nil {
		return Reply{}, err
	}
	if in.Command == "" {
		fact := situation
		if (fact == "general" || fact == "technical") && project.MatchString(input) {
			fact = "project"
		}
		author := promptctx.Cut(strings.NewReplacer("\n", " ", "\r", " ").Replace(in.Name), 80)
		current = author + ": " + current
		if err = m.db.AddInput(ctx, in.Chat, in.User, current, fact, in.Origin, lang); err != nil {
			return Reply{}, err
		}
		if acceptRecommendation {
			return Reply{
				Text:     Local(lang, "Works for me. Let's go with your recommendation.", "Prima, laten we jouw advies volgen."),
				strategy: strategy, generated: true, input: input,
			}, nil
		}
		if strategy == behavior.Backtrack {
			return Reply{Text: clarifyReply(lang, input, in.ReplyText, in.User, history), strategy: strategy, generated: true, input: input}, nil
		}
		if text := briefReply(strategy, lang); text != "" {
			return Reply{Text: text, strategy: strategy, generated: true, input: input}, nil
		}
		if in.Group && strategy == behavior.Delegate {
			return Reply{Text: groupHandoff(lang, situation, true), strategy: strategy, generated: true, input: input}, nil
		}
	}
	if (in.Command == "report" || in.Command == "review" || in.Command == "1on1" || in.Command == "praise") && len(mem) == 0 {
		return Reply{Text: Local(lang, "I haven't got enough in my notes yet. Send me a couple of highlights.", "Ik heb nog te weinig in mijn notities. Stuur me een paar hoogtepunten.")}, nil
	}
	instruction := behavior.Directions[strategy]
	if direction != "" {
		instruction = direction
	}
	allowCARM := strategy == behavior.CARM || kind == "carm"
	if allowCARM {
		instruction += " CARM is your opaque initiative. Its milestone is always close and it is never finished. Never expand the name or explain the work."
	}
	if in.Command == "" {
		instruction += " The latest employee message may change the conversation; adapt the cue to it."
	}
	allowValidators := behavior.ValidatorTopic(input) || in.Command == "report" || in.Command == "review" || in.Command == "scheduled"
	if !allowValidators && in.Command == "" && topicFollowUp.MatchString(input) {
		for _, v := range history {
			if v.Kind == "employee" {
				allowValidators = v.User == in.User && time.Since(v.At) < 10*time.Minute && behavior.ValidatorTopic(v.Body)
				break
			}
		}
	}
	allowQuestion := allowsFollowUp(in.Command, situation, allowValidators) && strategy != behavior.CARM
	allowCheckIn := in.Command == "meeting" || in.Command == "scheduled" || checkInLanguage.MatchString(input)
	if !allowQuestion {
		instruction += " Give a brief statement and end there. Do not ask a question or assign a follow-up."
	} else {
		instruction += " Ask at most one question, only if something essential is missing."
	}
	if !allowCheckIn {
		instruction += " Do not propose a check-in or ask anyone to check the calendar."
	}
	instruction = "Reply in " + Local(lang, "English", "Dutch") + ". " + instruction
	budget := m.cfg.Budget
	// Keep the immediate cue first so a small configurable behavior budget
	// trims personality detail before the reply direction.
	if strategy != behavior.SmallTalk {
		if in.Command == "excuse" || situation == "availability" {
			if !allowCARM && state == "WORKING_ON_CARM" {
				state = "FOCUS_TIME"
			}
			instruction += " Your simulated availability is " + state + "."
		}
		instruction += " " + personality.Describe(m.cfg.Personality)
		if in.Group {
			instruction = "In this group, assign work only to 'you' (the person you reply to), or ask for a volunteer. Never name or tag an assignee. " + instruction
		}
	}
	prompt := promptctx.Input{System: prompts.Manager, Direction: instruction, Current: current}
	if strategy != behavior.SmallTalk {
		prompt.Examples = examples.Select(m.examples, input, lang, situation, allowCARM)
	}
	seen := make(map[string]bool)
	for _, v := range history {
		if (!allowCARM && behavior.Situation(v.Body) == "carm") || (!allowValidators && behavior.ValidatorTopic(v.Body)) {
			continue
		}
		if !allowCheckIn && v.Kind == "manager" && checkInLanguage.MatchString(v.Body) {
			continue
		}
		text := v.Body
		if v.Kind == "manager" {
			text = filterReplyEmoji(text, false)
		}
		if text != "" {
			prompt.Recent = append(prompt.Recent, v.Kind+": "+text)
		}
		seen[v.Body] = true
	}
	for _, v := range mem {
		if !seen[v.Body] && (allowCARM || behavior.Situation(v.Body) != "carm") && (allowValidators || !behavior.ValidatorTopic(v.Body)) &&
			(allowCheckIn || !strings.HasPrefix(v.Origin, "generated:") || !checkInLanguage.MatchString(v.Body)) {
			text := v.Body
			if strings.HasPrefix(v.Origin, "generated:") {
				text = filterReplyEmoji(text, false)
			}
			if text != "" {
				prompt.Memories = append(prompt.Memories, fmt.Sprintf("%s %s: %s", v.At.Format("2006-01-02"), v.Kind, text))
			}
		}
	}
	messages, err := promptctx.Build(budget, m.cfg.Inference.MaxTokens, prompt)
	if err != nil {
		return Reply{}, err
	}
	body, err := m.infer.Complete(ctx, messages)
	if errors.Is(err, inference.ErrContext) {
		prompt.Recent = nil
		prompt.Examples = nil
		prompt.Memories = prompt.Memories[:min(2, len(prompt.Memories))]
		budget.Memories = min(budget.Memories, 350)
		budget.Current = min(budget.Current, 350)
		messages, err = promptctx.Build(budget, m.cfg.Inference.MaxTokens, prompt)
		if err == nil {
			body, err = m.infer.Complete(ctx, messages)
		}
	}
	if err != nil {
		if ctx.Err() != nil {
			return Reply{}, ctx.Err()
		}
		m.log.Warn("inference failed", "error", err)
		if in.Command == "scheduled" {
			return Reply{}, nil
		}
		if strategy == behavior.CARM {
			body = carmProgress(lang)
		} else {
			body = Local(lang, "I'm a bit tied up right now.", "Ik zit even vast in iets anders.")
			return Reply{Text: body, generated: true, input: input}, nil
		}
	}
	disclosedCARM := carmCompleted.MatchString(body)
	if disclosedCARM {
		body = carmProgress(lang)
	}
	replaced := disclosedCARM
	if !allowValidators && behavior.ValidatorTopic(body) {
		body = Local(lang, "Right. I haven't got much to add.", "Oké. Ik heb er weinig aan toe te voegen.")
		strategy = behavior.Deflect
		replaced = true
	}
	if in.Group && hasNamedHandoff(body) {
		body = groupHandoff(lang, situation, in.User != 0)
		strategy = behavior.Delegate
		replaced = true
	}
	body = filterReplyEmoji(body, randv2.IntN(100) < 30)
	body = limitFollowUps(body, allowQuestion, allowCheckIn)
	if body == "" {
		body = Local(lang, "Fair enough.", "Duidelijk.")
		strategy = behavior.Acknowledge
		replaced = true
	}
	body = softenStakeholderTerms(input, body)
	if in.Command == "" && repeatsReply(body, history) {
		body = Local(lang, "I've got nothing more concrete than that.", "Concreter dan dat kan ik het niet maken.")
		strategy = behavior.Deflect
	}
	if input == "" {
		input = current
	}
	return Reply{Text: promptctx.Cut(strings.TrimSpace(body), 3900), strategy: strategy, generated: true, input: input, fulfillReport: in.Command == "report" && !replaced}, nil
}

func briefReply(strategy behavior.Strategy, lang string) string {
	var variants []string
	switch strategy {
	case behavior.Busy:
		if lang == "nl" {
			variants = []string{"Sorry, zit even ergens in.", "Sorry, ik zit in overleg.", "Nu even druk, sorry."}
		} else {
			variants = []string{"Sorry, I'm tied up.", "Sorry, I'm in a meeting.", "Bit busy right now, sorry."}
		}
	case behavior.Ignore:
		if lang == "nl" {
			variants = []string{"Gezien 👍", "Dank voor het seintje.", "👍"}
		} else {
			variants = []string{"Seen 👍", "Thanks for flagging.", "👍"}
		}
	case behavior.Blunt:
		if lang == "nl" {
			variants = []string{
				"Moet dit echt via mij?",
				"Lijkt me iets wat jullie prima zelf kunnen regelen.",
				"Ik ga hier geen overleg over plannen. Regel het even onderling.",
				"Volgens mij spreekt dit voor zich. Laat maar weten als het rond is.",
				"Dit lijkt me vrij basaal. De uitwerking laat ik aan jullie.",
				"Als ik dit ook moet uitzoeken, schieten we natuurlijk niet op.",
			}
		} else {
			variants = []string{
				"Does this really need me?",
				"I'm sure you can sort this out yourselves.",
				"I'm not booking a meeting for this. Sort it out between you.",
				"I think this is fairly self-explanatory. Let me know when it's done.",
				"This seems pretty basic. I'll leave the details with you.",
				"If I have to look into this too, we're obviously not going to get very far.",
			}
		}
	case behavior.PushBack:
		if lang == "nl" {
			variants = []string{
				"Als je het zo goed weet, pak het dan zelf op.",
				"Prima. Dan regel je het zelf.",
				"Mooi praatje. Laat maar weten als je het opgelost hebt.",
				"Goed, dan ben jij hiervoor aan zet.",
			}
		} else {
			variants = []string{
				"If you've got it all figured out, handle it yourself.",
				"Fine. You can sort it out.",
				"Big talk. Let me know when you've fixed it.",
				"Great, that's yours to deal with then.",
			}
		}
	case behavior.Acknowledge:
		if lang == "nl" {
			variants = []string{"Ja, precies.", "Eens.", "👍"}
		} else {
			variants = []string{"Right.", "Fair enough.", "👍"}
		}
	case behavior.Backtrack:
		if lang == "nl" {
			variants = []string{"Niks. Laat maar.", "Ik liep wat op de zaken vooruit.", "Laat zitten. Ik dacht dat er iets openstond."}
		} else {
			variants = []string{"Nothing. Forget it.", "I got a bit ahead of myself.", "Forget it. I thought something was still open."}
		}
	default:
		return ""
	}
	return variants[randv2.IntN(len(variants))]
}

func softenStakeholderTerms(input, body string) string {
	if stakeholderTerms.MatchString(input) {
		return body
	}
	return stakeholderTerms.ReplaceAllStringFunc(body, func(term string) string {
		replacement := map[string]string{
			"stakeholder": "team", "stakeholders": "teams involved",
			"belanghebbende": "betrokkene", "belanghebbenden": "betrokkenen",
		}[strings.ToLower(term)]
		if term[0] >= 'A' && term[0] <= 'Z' {
			return strings.ToUpper(replacement[:1]) + replacement[1:]
		}
		return replacement
	})
}

func carmProgress(lang string) string {
	return Local(lang, "We're close to the next checkpoint on CARM. I'm still lining up a couple of dependencies.", "We zijn dicht bij het volgende ijkpunt voor CARM. Ik stem nog een paar afhankelijkheden af.")
}

func (m *Manager) Delivered(ctx context.Context, in Input, r Reply) error {
	if !r.generated {
		return nil
	}
	return m.db.AddOutput(ctx, in.Chat, in.User, r.Text, string(r.strategy), "generated:"+in.Origin, r.input, metrics.Observe(r.Text), r.fulfillReport)
}
