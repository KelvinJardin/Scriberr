package words

import (
	"bufio"
	"os"
	"slices"
	"strings"
	"unicode"

	"scriberr/internal/final"
	"scriberr/internal/models"
	"scriberr/internal/transcription/interfaces"
)

const (
	unsureScore = 0.60 // below this the transcriber may have heard something else
	maxHear     = 40   // words of one recording that are heard again
	maxAsk      = 15   // words of one recording that the user is asked about
	around      = 3.5  // seconds heard again before and after the word
	maxSpan     = 4    // words that one answer can replace
)

// spoken are words that people say and that word lists do not have.
const spoken = `yeah yep yup nah nope okay ok um umm uh uhm erm hmm hm mm mmm mhm huh ah aha oh ooh gonna wanna gotta kinda sorta dunno cuz
 cos innit ain't y'all app apps email emails online website websites wifi laptop laptops podcast blog google youtube whatsapp iphone android
 ish tv pc ui ux api apis ai url urls thingy thingies whatnot blah bloke telly`

// technical are words of software work that word lists do not have.
const technical = `config configs configure dev devs prod repo repos webapp webapps webhook webhooks endpoint endpoints backend backends
 frontend frontends middleware hotfix hotfixes bugfix changelog refactor refactored refactoring rollout rollback standup standups sprint
 backlog admin admins auth oauth sso saml login logins logout signup username usernames timestamp timestamps metadata dataset datasets
 dropdown dropdowns checkbox checkboxes popup popups tooltip tooltips scrollbar sidebar navbar viewport screenshot screenshots
 linux ubuntu debian docker kubernetes ansible terraform nginx apache github gitlab git jenkins jira confluence trello slack
 javascript typescript python java php html css json xml yaml csv sql mysql postgres postgresql sqlite mongodb redis graphql
 laravel django nodejs npm webpack async sync localhost dns ssl tls ssh ftp sftp vpn http https ip ips cpu gpu ram ssd usb
 aws azure vm vms cron crons regex enum enums boolean param params env vars int bool null nullable workflow workflows onboarding
 dashboard dashboards analytics chatbot chatbots plugin plugins addon addons submodule runtime codebase codebases microsoft`

// small are words that change nothing when they are heard wrong.
const small = `a an the and or but so to of in on at it its it's is was be been are were am i you he she we they me him her us them my your his
 our their this that these those there here then than if as for from with by not no yes do does did don't didn't have has had will would
 can could should just like what when where who why how which all any some one well now too also very really okay right yeah oh um uh
 i'm you're we're they're he's she's that's there's what's i've we've i'll we'll i'd going gonna get got go up out about`

func setOf(text string) map[string]bool {
	set := map[string]bool{}
	for _, w := range strings.Fields(text) {
		set[w] = true
	}
	return set
}

var smallWords = setOf(small)

// loadEnglish reads word lists with one word on each line. It returns nil when there are none.
func loadEnglish(paths []string) map[string]bool {
	var words map[string]bool
	for _, path := range paths {
		file, err := os.Open(path)
		if err != nil {
			continue
		}
		if words == nil {
			words = setOf(spoken + " " + technical)
		}
		for lines := bufio.NewScanner(file); lines.Scan(); {
			words[final.Key(lines.Text())] = true
		}
		file.Close()
	}
	return words
}

// vocabulary is every word that needs no question.
type vocabulary struct {
	english map[string]bool // nil: no word list, so no word is unknown
	own     map[string]bool // names, terms and ignored words
}

func (v vocabulary) has(key string) bool {
	if v.english == nil {
		return true
	}
	for _, ending := range []string{"'s", "'ll", "'d", "'ve", "'re", "n't", "'"} {
		if base, ok := strings.CutSuffix(key, ending); ok {
			key = base
			break
		}
	}
	if v.english[key] || v.own[key] || len([]rune(key)) < 3 || strings.ContainsFunc(key, unicode.IsDigit) {
		return true
	}
	if parts := strings.FieldsFunc(key, isJoin); len(parts) > 1 {
		return !slices.ContainsFunc(parts, func(p string) bool { return !v.has(p) })
	}
	return false
}

func isJoin(r rune) bool { return r == '-' || r == '/' || r == '.' || r == '_' }

// candidate is a word to look at, with its place in the words of the recording.
type candidate struct {
	at, count int
	key       string
	unknown   bool
	score     float64
}

func bare(word string) string {
	word = strings.TrimFunc(word, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	for _, ending := range []string{"'s", "’s"} {
		word = strings.TrimSuffix(word, ending)
	}
	return word
}

// find lists the words that may be wrong: unknown words first, then the least certain ones.
// Scores are only used when they tell how sure the model was of the word.
func find(words []interfaces.TranscriptWord, known vocabulary, scored bool) []candidate {
	var found []candidate
	unknown := map[string]int{}
	for i, w := range words {
		key := final.Key(bare(w.Word))
		switch {
		case key == "":
		case !known.has(key):
			if at, ok := unknown[key]; ok {
				found[at].count++
				continue
			}
			unknown[key] = len(found)
			found = append(found, candidate{i, 1, key, true, w.Score})
		case scored && w.Score < unsureScore && len([]rune(key)) >= 4 && !smallWords[key] && !known.own[key] && !strings.ContainsFunc(key, unicode.IsDigit):
			found = append(found, candidate{i, 1, key, false, w.Score})
		}
	}
	slices.SortStableFunc(found, func(a, b candidate) int {
		switch {
		case a.unknown != b.unknown && a.unknown:
			return -1
		case a.unknown != b.unknown:
			return 1
		case a.unknown:
			return b.count - a.count
		case a.score < b.score:
			return -1
		case a.score > b.score:
			return 1
		}
		return 0
	})
	return found[:min(len(found), maxHear)]
}

// compare puts what was heard again next to the transcript. It returns the words of the
// transcript that are different, from and to, and what was heard instead. Same means that
// both heard the same word. Neither same nor text means that there is nothing to compare.
// Loose also accepts other words at the end of the sound, where it is less certain that
// they are in the same place.
func compare(words []string, at int, again []string, loose bool) (from, to int, text string, same bool) {
	a, b := make([]string, len(words)), make([]string, len(again))
	for i, w := range words {
		a[i] = final.Key(w)
	}
	for i, w := range again {
		b[i] = final.Key(w)
	}
	// The longest row of words that both have.
	best := make([][]int, len(a)+1)
	for i := range best {
		best[i] = make([]int, len(b)+1)
	}
	for i := len(a) - 1; i >= 0; i-- {
		for j := len(b) - 1; j >= 0; j-- {
			if a[i] == b[j] && a[i] != "" {
				best[i][j] = best[i+1][j+1] + 1
			} else {
				best[i][j] = max(best[i+1][j], best[i][j+1])
			}
		}
	}
	match := make([]int, len(a))
	for i := range match {
		match[i] = -1
	}
	for i, j := 0, 0; i < len(a) && j < len(b); {
		switch {
		case a[i] == b[j] && a[i] != "":
			match[i] = j
			i, j = i+1, j+1
		case best[i+1][j] >= best[i][j+1]:
			i++
		default:
			j++
		}
	}
	if match[at] >= 0 {
		return at, at + 1, "", true
	}
	from, to = at, at+1
	for from > 0 && match[from-1] < 0 {
		from--
	}
	for to < len(a) && match[to] < 0 {
		to++
	}
	left, right := 0, len(again)
	if from > 0 {
		left = match[from-1] + 1
	}
	if to < len(a) {
		right = match[to]
	}
	heard := again[left:right]
	if from == 0 || to == len(a) { // the edge of the sound: only one side to hold on to, or none
		if !loose || to-from == len(a) || len(heard) > to-from+1 {
			return at, at + 1, "", false
		}
	}
	if len(heard) == 0 || len(heard) > maxSpan || to-from > maxSpan {
		return at, at + 1, "", false
	}
	return from, to, strings.TrimFunc(strings.Join(heard, " "), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }), false
}

// matters tells whether a difference between two known words is worth a question.
func matters(heard, other string) bool {
	a, b := final.Key(heard), final.Key(other)
	if a == b || b == "" || strings.ContainsFunc(b, unicode.IsDigit) {
		return false
	}
	joined := func(s string) string {
		return strings.Map(func(r rune) rune {
			if isJoin(r) || r == ' ' || r == '\'' {
				return -1
			}
			return r
		}, s)
	}
	a, b = joined(a), joined(b)
	if a == b {
		return false
	}
	// "receive" and "received": the meaning stays.
	short, long := a, b
	if len(short) > len(long) {
		short, long = long, short
	}
	if strings.HasPrefix(long, short) && len(long)-len(short) <= 3 {
		return false
	}
	for _, w := range strings.Fields(final.Key(other)) {
		if !smallWords[w] {
			return true
		}
	}
	return false
}

// similar lists the names and terms that look most like what was heard.
func similar(heard []string, names []string) []string {
	type scored struct {
		name  string
		score float64
	}
	var found []scored
	for _, name := range names {
		best := 0.0
		for _, h := range heard {
			best = max(best, final.Alike(final.Key(h), final.Key(name)))
		}
		if best >= 0.55 {
			found = append(found, scored{name, best})
		}
	}
	slices.SortStableFunc(found, func(a, b scored) int {
		switch {
		case a.score > b.score:
			return -1
		case a.score < b.score:
			return 1
		}
		return 0
	})
	list := []string{}
	for _, f := range found[:min(3, len(found))] {
		list = append(list, f.name)
	}
	return list
}

func ownWords(terms []models.Term, people []string) map[string]bool {
	own := map[string]bool{}
	add := func(text string) {
		for _, w := range strings.Fields(final.Key(text)) {
			own[w] = true
		}
	}
	for _, t := range terms {
		add(t.Text)
	}
	for _, p := range people {
		add(p)
	}
	return own
}
