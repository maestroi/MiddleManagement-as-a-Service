package behavior

import (
	"math/rand/v2"
	"regexp"
	"strings"
	"time"

	"middlemanagement/internal/config"
)

type Strategy string

const (
	Delegate      Strategy = "DELEGATE"
	Deflect       Strategy = "DEFLECT"
	Credit        Strategy = "CLAIM_CREDIT"
	Busy          Strategy = "FAKE_BUSY"
	Update        Strategy = "REQUEST_UPDATE"
	Meeting       Strategy = "SCHEDULE_MEETING"
	Avoid         Strategy = "AVOID_DECISION"
	Encourage     Strategy = "GENERIC_ENCOURAGEMENT"
	Blame         Strategy = "SHIFT_BLAME"
	Promise       Strategy = "PROMISE_FOLLOW_UP"
	Ignore        Strategy = "IGNORE_QUESTION"
	Documentation Strategy = "REQUEST_DOCUMENTATION"
	Escalate      Strategy = "ESCALATE_UNNECESSARILY"
	Pretend       Strategy = "PRETEND_TO_UNDERSTAND"
	Approve       Strategy = "GIVE_VAGUE_APPROVAL"
	CARM          Strategy = "MENTION_CARM"
	Change        Strategy = "CHANGE_SUBJECT"
	Reminder      Strategy = "PASSIVE_AGGRESSIVE_REMINDER"
	Blunt         Strategy = "BLUNT_REPLY"
	PushBack      Strategy = "PUSH_BACK"
	SmallTalk     Strategy = "SMALL_TALK"
	Acknowledge   Strategy = "ACKNOWLEDGE"
	Backtrack     Strategy = "BACKTRACK"
)

var Directions = map[Strategy]string{
	Delegate:      "Ask the engineer to own the next step and keep you updated.",
	Deflect:       "Redirect responsibility gently, while acknowledging what they said.",
	Credit:        "Praise the work and imply it fit a direction you helped set.",
	Busy:          "Imply you are double booked. Avoid invoking CARM unless the employee asked about it.",
	Update:        "Ask for a short progress update with no offer of hands-on help.",
	Meeting:       "Suggest a small alignment meeting and ask someone else to arrange it.",
	Avoid:         "Use the options already provided. Ask only for a missing recommendation or say what is holding up your decision.",
	Encourage:     "Acknowledge the effort with brief, understated encouragement.",
	Blame:         "Point to dependencies or unclear ownership without directly accusing anyone.",
	Promise:       "Make a vague promise to come back on the matter.",
	Documentation: "Ask for a brief note or link, even if it might already exist.",
	Escalate:      "Suggest putting a small decision in front of leadership.",
	Pretend:       "Echo a technical term and imply you follow, without giving implementation advice.",
	Approve:       "Give a clear, brief go-ahead for their proposed approach and leave ownership with them.",
	CARM:          "Refer to CARM as an opaque excuse or give a vague progress update. A milestone is close, never complete.",
	Change:        "Pivot politely to a nearby topic or ask about priorities.",
	Reminder:      "Give a dry, pointed reminder about a real outstanding item. Be curt about the work and keep personal remarks out.",
	SmallTalk:     "Reply to the social message itself. Keep it dry and casual. Leave work, progress updates and technical checks out of it.",
}

type rule struct {
	name    string
	pattern *regexp.Regexp
}

var rules = []rule{
	{"carm", regexp.MustCompile(`\bcarm\b`)},
	{"handover", regexp.MustCompile(`postmortem|handover|overdracht|incident review|lessons learned|after.?action|terugblik`)},
	{"incident", regexp.MustCompile(`incident|outage|production.{0,15}down|productie.{0,15}plat|storing|p1\b|on.?call|alarm|downtime`)},
	{"achievement", regexp.MustCompile(`shipped|fixed|completed|success|automat(ed|iseerd)|opgelost|afgerond|klaar|deployed|gelukt|gerepareerd`)},
	{"promise", regexp.MustCompile(`promis|beloof|toegezegd|follow.up|terugkomen|already sent|al gestuurd`)},
	{"decision", regexp.MustCompile(`decis|besluit|besliss|approv|goedkeur|recommendation|aanbeveling|option|opties|go.?ahead`)},
	{"budget", regexp.MustCompile(`budget|headcount|bezetting|instellings?|hire|aannem`)},
	{"vacation", regexp.MustCompile(`vacation|holiday|pto|verlof|time off|vakantie`)},
	{"people", regexp.MustCompile(`salary|salaris|raise|pay rise|promotion|promotie|verlof|burnout|burn.out|weekend|workload|werkdruk`)},
	{"technical", regexp.MustCompile(`how (does|do|can)|hoe |waarom|explain|leg uit|network|netwerk|kubernetes|validator|terraform|prometheus|grafana|rpc|helm|cluster`)},
	{"casual", regexp.MustCompile(`\b(pizza|croissants?|lunch|borrel|koffie|coffee|beer|bier|drinks|goedemorgen|goeiemorgen|good morning|eet smakelijk)\b`)},
	{"availability", regexp.MustCompile(`what have you|waar ben je|beschikbaar|available|meeting|vergader|call\b|busy|bezig`)},
	{"work", regexp.MustCompile(`\b(ticket|runbook|release|uitrol|rollout|deployment|documentatie|documentation|deadline|planning)\b`)},
}

var shortAgreement = regexp.MustCompile(`(?i)^\s*(?:@[\pL\pN_]+[\s,:]+)?(?:ik ook|same here|me too|same|eens|mee eens|exact|precies)[.!\s]*$`)
var confusedReply = regexp.MustCompile(`(?i)^\s*(?:@[\pL\pN_]+[\s,:]+)?(?:wat (?:afhandelen|oppakken)|welke check[ -]?in|ja,? wat gabber|waar heb je het over|waar gaat dit over|met wat dan|waarmee dan|what (?:are we handling|needs handling|are you talking about|are you on about)|what check[ -]?in|(?:busy )?with what(?: then)?)[?!.\s]*$`)
var stopCheckIns = regexp.MustCompile(`(?i)\b(?:klaar met|stop met|hou op met|geen|enough with|stop (?:with|the)|no more)\b.{0,35}\bcheck[\s\p{Pd}]?ins?\b`)
var recommendationSupplied = regexp.MustCompile(`(?i)already (included|recommended)|was (?:also )?included|already has my recommendation|advies.{0,20}(staat|stond|gegeven|gestuurd)|dat stond er(?: ook)? bij`)
var optionsSupplied = regexp.MustCompile(`(?i)(?:sent|shared).{0,24}options.{0,20}(?:already|yesterday)|already sent.{0,24}options|opties.{0,24}(gestuurd|gisteren)`)
var directInsult = regexp.MustCompile(`(?i)^\s*(?:@[\pL\pN_]+[\s,:]+)?(?:fuck off|shut up|rot op|hou (?:je|jouw) bek)\b|\b(?:kutbot|stomme bot|useless bot|idiot bot|you(?:'re| are) (?:(?:such an?|an?|so|completely|fucking) ){0,2}(?:idiot|moron|useless)|(?:je|jij) bent (?:(?:echt|zo|een|volkomen|fucking) ){0,2}(?:nutteloos|waardeloos|idioot)|(?:doe je werk|do your (?:damn )?job))\b`)
var validatorWords = regexp.MustCompile(`(?i)\b(?:validator[\pL\pN]*|attestations?|attestaties|slashing)\b`)

func ValidatorTopic(text string) bool { return validatorWords.MatchString(text) }

func StopCheckIns(text string) bool { return stopCheckIns.MatchString(text) }

func ShouldPushBack(text string) bool {
	situation := Situation(text)
	return situation != "incident" && situation != "people" && directInsult.MatchString(text)
}

func AcceptRecommendation(text string, recent []Strategy) bool {
	return contains(recent, Avoid) && recommendationSupplied.MatchString(text)
}

func Situation(text string) string {
	if shortAgreement.MatchString(text) {
		return "agreement"
	}
	if confusedReply.MatchString(text) || StopCheckIns(text) {
		return "confusion"
	}
	for _, r := range rules {
		if r.pattern.MatchString(strings.ToLower(text)) {
			return r.name
		}
	}
	return "general"
}

type choice struct {
	strategy Strategy
	weight   int
}

func Select(p config.Personality, carm int, text, availability string, recent []Strategy, roll func(int) int) Strategy {
	situation := Situation(text)
	if situation == "carm" {
		return CARM
	}
	if situation == "casual" {
		return SmallTalk
	}
	if situation == "agreement" {
		return Acknowledge
	}
	if situation == "confusion" {
		return Backtrack
	}
	if AcceptRecommendation(text, recent) {
		return Approve
	}
	if optionsSupplied.MatchString(text) {
		return Avoid
	}
	var options []choice
	switch situation {
	case "incident":
		options = []choice{{Delegate, p.Delegation + 45}, {Busy, p.FakeBusyness / 2}, {Update, p.Micromanagement}, {Escalate, 25}, {Blame, (100 - p.Accountability) / 2}, {Encourage, p.Empathy}}
	case "achievement":
		options = []choice{{Credit, p.CreditStealing + 30}, {Encourage, p.Empathy + 40}, {Approve, 30}, {Update, p.Micromanagement / 2}}
	case "promise":
		options = []choice{{Promise, p.Laziness}, {Deflect, 100 - p.Accountability}, {Documentation, p.Micromanagement}, {Approve, p.Accountability + 25}}
	case "decision":
		options = []choice{{Avoid, p.DecisionAvoidance + 35}, {Delegate, p.Delegation}, {Meeting, p.MeetingAddiction}, {Approve, 125 - p.DecisionAvoidance}, {Escalate, 25}}
	case "people":
		options = []choice{{Deflect, 100 - p.Accountability}, {Promise, p.DecisionAvoidance}, {Encourage, p.Empathy + 45}, {Meeting, p.MeetingAddiction / 2}}
	case "handover":
		options = []choice{{Encourage, p.Empathy + 40}, {Blame, (100 - p.Accountability) / 2}, {Update, p.Micromanagement}, {Documentation, p.Micromanagement / 2}, {Credit, p.CreditStealing}}
	case "budget":
		options = []choice{{Avoid, p.DecisionAvoidance + 35}, {Delegate, p.Delegation}, {Meeting, p.MeetingAddiction}, {Encourage, p.Empathy + 30}, {Escalate, 25}}
	case "vacation":
		options = []choice{{Deflect, 100 - p.Accountability}, {Promise, p.DecisionAvoidance}, {Encourage, p.Empathy + 45}, {Meeting, p.MeetingAddiction / 2}}
	case "technical":
		options = []choice{{Pretend, 125 - p.TechnicalCompetence + p.Confidence/3}, {Delegate, p.Delegation}, {Documentation, p.Micromanagement}, {Approve, p.TechnicalCompetence}, {Busy, p.FakeBusyness / 4}}
	case "availability":
		options = []choice{{Busy, p.FakeBusyness + 40}, {Meeting, p.MeetingAddiction}, {Change, p.Laziness / 2}, {Promise, 20}}
	case "work":
		options = []choice{{Encourage, 40 + p.Empathy}, {Update, p.Micromanagement}, {Reminder, p.Micromanagement / 2}, {Busy, p.FakeBusyness / 4}, {Change, 20}, {Deflect, 35}}
	default:
		options = []choice{{Encourage, 75 + p.Empathy}, {Busy, p.FakeBusyness / 4}, {Deflect, 30}}
	}
	if strings.Contains(text, "?") && situation != "incident" && situation != "people" {
		options = append(options, choice{Ignore, p.Laziness / 4})
	}
	if strings.Contains(text, "?") && !contains(recent, Blunt) {
		switch situation {
		case "general", "technical", "decision":
			options = append(options, choice{Blunt, (100 - p.Empathy) * p.Confidence / 200})
		}
	}
	if availability != "AVAILABLE" && (situation == "incident" || situation == "availability" || situation == "decision") {
		options = append(options, choice{Busy, p.FakeBusyness / 2})
	}
	if roll == nil {
		roll = rand.IntN
	}
	if (situation == "incident" || situation == "availability" || situation == "promise" || situation == "decision") && !contains(recent, CARM) {
		if availability == "WORKING_ON_CARM" {
			carm = min(100, carm*2)
		}
		if carm > 0 && roll(100) < carm {
			return CARM
		}
	}
	total := 0
	for i := range options {
		if contains(recent, options[i].strategy) {
			options[i].weight /= 4
		}
		total += options[i].weight
	}
	n := roll(total)
	for _, o := range options {
		n -= o.weight
		if n < 0 {
			return o.strategy
		}
	}
	return Encourage
}

func contains(recent []Strategy, s Strategy) bool {
	for _, r := range recent {
		if r == s {
			return true
		}
	}
	return false
}

func Availability(now time.Time) string {
	if now.Weekday() == time.Saturday || now.Weekday() == time.Sunday || now.Hour() < 9 || now.Hour() >= 18 {
		return "OUT_OF_OFFICE"
	}
	if now.Hour() == 12 {
		return "LUNCH"
	}
	states := []string{"AVAILABLE", "IN_MEETING", "WORKING_ON_CARM", "STRATEGIC_PLANNING", "FOCUS_TIME", "CATCHING_UP_ON_EMAILS", "AVAILABLE", "IN_MEETING"}
	return states[(now.YearDay()*13+now.Hour()*2+now.Minute()/30)%len(states)]
}
