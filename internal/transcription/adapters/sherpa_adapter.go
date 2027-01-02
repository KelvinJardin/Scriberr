package adapters

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"scriberr/internal/final"
	"scriberr/internal/transcription/interfaces"
	"scriberr/pkg/logger"
)

const (
	sherpaRate     = 16000
	sherpaMaxPiece = 30 * sherpaRate // the model works best on pieces up to this length
	sherpaMinPiece = 15 * sherpaRate
	sherpaBatch    = 16 // pieces for each start of the program
	sherpaThreads  = 8

	// How strongly the names and terms pull. Higher finds more of them, but also hears them
	// where nobody says them.
	sherpaTermScore = 1.0
	// How much a word must look like a term to be replaced by it, from 0 to 1. Less is enough
	// when the model was not sure of the word.
	termAlike       = 0.45
	termAlikeUnsure = 0.3
	unsureWord      = 0.6

	silence      = 30  // loudest sample of a piece without sound, of 32768
	sentenceGap  = 1.2 // seconds without words that end a sentence
	longSentence = 40  // words after which a comma may end a sentence too
)

// SherpaAdapter transcribes with Parakeet TDT 0.6b v2 (English) in the sherpa-onnx program.
// It needs no GPU and no Python, and it listens for the names and terms of the user.
type SherpaAdapter struct {
	*BaseAdapter
	program string
	model   string
}

// FindSherpa looks for the sherpa-onnx program and the Parakeet model in a folder.
func FindSherpa(dir string) (program, model string, ok bool) {
	programs, _ := filepath.Glob(filepath.Join(dir, "sherpa-onnx-v*", "bin", "sherpa-onnx-offline"))
	models, _ := filepath.Glob(filepath.Join(dir, "sherpa-onnx-nemo-parakeet-tdt-*", "tokens.txt"))
	if len(programs) == 0 || len(models) == 0 {
		return "", "", false
	}
	return programs[len(programs)-1], filepath.Dir(models[len(models)-1]), true
}

// NewSherpaAdapter creates the adapter for a program and a model folder.
func NewSherpaAdapter(program, model string) *SherpaAdapter {
	capabilities := interfaces.ModelCapabilities{
		ModelID:            ModelParakeetID,
		ModelFamily:        "nvidia_parakeet",
		DisplayName:        "NVIDIA Parakeet TDT 0.6B v2",
		Description:        "Fast English transcription on the processor, with your dictionary",
		Version:            "v2",
		SupportedLanguages: []string{"en"},
		SupportedFormats:   []string{"wav", "flac", "mp3", "m4a", "ogg"},
		Features:           map[string]bool{"timestamps": true, "word_level": true, "fast_inference": true},
		Metadata:           map[string]string{"engine": "sherpa-onnx", "sample_rate": "16000"},
	}
	return &SherpaAdapter{BaseAdapter: NewBaseAdapter(ModelParakeetID, filepath.Dir(program), capabilities, nil), program: program, model: model}
}

// ModelParakeetID is the name under which both Parakeet adapters are registered.
const ModelParakeetID = "parakeet"

// GetSupportedModels returns the model in the folder.
func (s *SherpaAdapter) GetSupportedModels() []string { return []string{filepath.Base(s.model)} }

// PrepareEnvironment has nothing to install.
func (s *SherpaAdapter) PrepareEnvironment(context.Context) error {
	s.initialized = true
	return nil
}

// Transcribe cuts the recording at quiet moments and transcribes the pieces.
func (s *SherpaAdapter) Transcribe(ctx context.Context, input interfaces.AudioInput, params map[string]interface{}, procCtx interfaces.ProcessingContext) (*interfaces.TranscriptResult, error) {
	started := time.Now()
	s.LogProcessingStart(input, procCtx)
	dir, err := s.CreateTempDirectory(procCtx)
	if err != nil {
		return nil, err
	}
	defer s.CleanupTempDirectory(dir)

	terms, _ := params["terms"].([]string)
	args := s.arguments()
	terms = sayableTerms(terms)
	termArgs, err := s.termArguments(dir, terms)
	if err != nil {
		return nil, err
	}

	var words []interfaces.TranscriptWord
	var batch []piece
	total, done := input.Duration.Seconds(), 0.0
	run := func() error {
		if len(batch) == 0 {
			return nil
		}
		heard, err := s.run(ctx, args, batch)
		if err != nil {
			return err
		}
		if len(terms) > 0 {
			// Listening for terms leaves out whole sentences now and then, so this second pass
			// only says where a term is.
			again, err := s.run(ctx, append(slices.Clone(args), termArgs...), batch)
			if err != nil {
				return err
			}
			heard = putTerms(heard, again, terms)
		}
		words = append(words, heard...)
		done = batch[len(batch)-1].start
		logger.Info("Transcribing", "job_id", procCtx.JobID, "done_seconds", int(done), "of_seconds", int(total))
		for _, p := range batch {
			os.Remove(p.path)
		}
		batch = batch[:0]
		return nil
	}
	err = cutPieces(ctx, input.FilePath, dir, func(p piece) error {
		if batch = append(batch, p); len(batch) < sherpaBatch {
			return nil
		}
		return run()
	})
	if err == nil {
		err = run()
	}
	if err != nil {
		return nil, err
	}

	segments := sentences(words)
	all := make([]string, len(segments))
	for i, seg := range segments {
		all[i] = seg.Text
	}
	result := &interfaces.TranscriptResult{
		Text: strings.Join(all, " "), Language: "en", Segments: segments, WordSegments: words,
		ProcessingTime: time.Since(started), ModelUsed: "parakeet-tdt-0.6b-v2",
		Metadata: map[string]string{"engine": "sherpa-onnx", "terms": fmt.Sprint(len(terms))},
	}
	s.LogProcessingEnd(procCtx, time.Since(started), nil)
	return result, nil
}

var sayable = regexp.MustCompile(`^[A-Za-z][A-Za-z' .-]*$`)

// arguments builds the command line without the sound files.
func (s *SherpaAdapter) arguments() []string {
	args := []string{
		fmt.Sprintf("--num-threads=%d", sherpaThreads), "--model-type=nemo_transducer", "--tokens=" + filepath.Join(s.model, "tokens.txt"),
	}
	for _, part := range []string{"encoder", "decoder", "joiner"} {
		args = append(args, fmt.Sprintf("--%s=%s", part, filepath.Join(s.model, part+".int8.onnx")))
	}
	return args
}

// sayableTerms leaves out what the program cannot listen for: it stops at letters that the
// model does not have.
func sayableTerms(terms []string) []string {
	var list []string
	for _, term := range terms {
		if sayable.MatchString(term) && len(term) >= 3 {
			list = append(list, term)
		}
	}
	return list
}

// termArguments builds the extra arguments to listen for terms.
func (s *SherpaAdapter) termArguments(dir string, terms []string) ([]string, error) {
	if len(terms) == 0 {
		return nil, nil
	}
	tokens, err := os.ReadFile(filepath.Join(s.model, "tokens.txt"))
	if err != nil {
		return nil, err
	}
	// The pieces of words of the model, the most common first.
	var vocabulary strings.Builder
	for i, line := range strings.Split(strings.TrimSpace(string(tokens)), "\n") {
		token, _, _ := strings.Cut(line, " ")
		fmt.Fprintf(&vocabulary, "%s\t-%d\n", token, i+1)
	}
	listen := strings.NewReplacer("-", " ", ".", " ").Replace(strings.Join(terms, "\n")) + "\n"
	vocabularyPath, termsPath := filepath.Join(dir, "bpe.vocab"), filepath.Join(dir, "terms.txt")
	if err := os.WriteFile(vocabularyPath, []byte(vocabulary.String()), 0600); err != nil {
		return nil, err
	}
	if err := os.WriteFile(termsPath, []byte(listen), 0600); err != nil {
		return nil, err
	}
	return []string{"--decoding-method=modified_beam_search", "--hotwords-file=" + termsPath,
		fmt.Sprintf("--hotwords-score=%.1f", sherpaTermScore), "--modeling-unit=bpe", "--bpe-vocab=" + vocabularyPath}, nil
}

// putTerms writes the terms that were heard in the second pass into the text of the first one,
// where that has something that sounds like it.
func putTerms(words, again []interfaces.TranscriptWord, terms []string) []interfaces.TranscriptWord {
	for _, term := range terms {
		key := final.Key(term)
		size := len(strings.Fields(key))
		for i := 0; size > 0 && i+size <= len(again); i++ {
			if final.Key(joined(again[i:i+size])) != key {
				continue
			}
			// The words of the first pass at that moment.
			start, end := again[i].Start-0.2, again[i+size-1].End+0.2
			from := slices.IndexFunc(words, func(w interfaces.TranscriptWord) bool { return (w.Start+w.End)/2 >= start })
			if from < 0 {
				break
			}
			to := from
			for to < len(words) && (words[to].Start+words[to].End)/2 <= end {
				to++
			}
			// The word before or after can be in that moment too: take the part that fits best.
			best, a, b := 0.0, 0, 0
			for x := from; x < to; x++ {
				for y := x + 1; y <= to; y++ {
					if score := final.Alike(final.Key(joined(words[x:y])), key); score > best {
						best, a, b = score, x, y
					}
				}
			}
			sure := 1.0
			for _, w := range words[a:b] {
				sure = min(sure, w.Score)
			}
			if best == 1 || best < termAlikeUnsure || (best < termAlike && sure >= unsureWord) {
				continue
			}
			w := words[a]
			last := words[b-1]
			bare := strings.TrimRight(last.Word, ".,?!;:")
			w.Word, w.End, w.Score = term+last.Word[len(bare):], last.End, again[i].Score
			var put []interfaces.TranscriptWord
			for n, part := range strings.Fields(w.Word) { // each word keeps its own time
				step := (w.End - w.Start) / float64(len(strings.Fields(w.Word)))
				one := w
				one.Word, one.Start, one.End = part, w.Start+float64(n)*step, w.Start+float64(n+1)*step
				put = append(put, one)
			}
			words = slices.Replace(words, a, b, put...)
		}
	}
	return words
}

func joined(words []interfaces.TranscriptWord) string {
	all := make([]string, len(words))
	for i, w := range words {
		all[i] = w.Word
	}
	return strings.Join(all, " ")
}

// piece is a part of the recording in its own sound file.
type piece struct {
	path  string
	start float64
}

// cutPieces reads the recording from start to end, so that a long one needs little memory.
// Pieces without any sound are left out.
func cutPieces(ctx context.Context, audio, dir string, use func(piece) error) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	cmd := exec.CommandContext(ctx, "ffmpeg", "-nostdin", "-v", "error", "-i", audio,
		"-vn", "-ac", "1", "-ar", fmt.Sprint(sherpaRate), "-f", "s16le", "-")
	var problem bytes.Buffer
	cmd.Stderr = &problem
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	sound := bufio.NewReaderSize(out, 1<<20)
	var samples []int16
	at, n, ended := 0, 0, false
	for !ended || len(samples) > 0 {
		for !ended && len(samples) < sherpaMaxPiece {
			raw := make([]byte, 2*(sherpaMaxPiece-len(samples)))
			got, err := io.ReadFull(sound, raw)
			for i := 0; i+1 < got; i += 2 {
				samples = append(samples, int16(binary.LittleEndian.Uint16(raw[i:])))
			}
			if err == io.EOF || err == io.ErrUnexpectedEOF {
				ended = true
			} else if err != nil {
				_ = cmd.Wait()
				return err
			}
		}
		if len(samples) == 0 {
			break
		}
		end := len(samples)
		if !ended || end == sherpaMaxPiece {
			end = quietest(samples)
		}
		if loudest(samples[:end]) > silence {
			p := piece{filepath.Join(dir, fmt.Sprintf("%06d.wav", n)), float64(at) / sherpaRate}
			if err := writeWav(p.path, samples[:end]); err != nil {
				return err
			}
			if err := use(p); err != nil {
				cancel()
				_ = cmd.Wait()
				return err
			}
		}
		n++
		at += end
		samples = append([]int16(nil), samples[end:]...)
	}
	if err := cmd.Wait(); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fmt.Errorf("cannot read the sound: %w: %s", err, strings.TrimSpace(problem.String()))
	}
	if at == 0 {
		return fmt.Errorf("the recording has no sound")
	}
	return nil
}

func loudest(samples []int16) int {
	top := 0
	for _, x := range samples {
		top = max(top, int(x), -int(x))
	}
	return top
}

// quietest finds the best place to cut in the second half of a piece: the middle of the
// quietest 0.3 seconds.
func quietest(samples []int16) int {
	const step, window = sherpaRate / 50, 15 // 20 ms, 0.3 s
	var energy []float64
	for i := min(sherpaMinPiece, len(samples)/2); i+step <= len(samples); i += step {
		sum := 0.0
		for _, x := range samples[i : i+step] {
			sum += float64(x) * float64(x)
		}
		energy = append(energy, sum)
	}
	if len(energy) < window {
		return len(samples)
	}
	sum := 0.0
	for _, e := range energy[:window] {
		sum += e
	}
	best, at := sum, 0
	for i := window; i < len(energy); i++ {
		sum += energy[i] - energy[i-window]
		if sum <= best { // the last one: longer pieces give better text
			best, at = sum, i-window+1
		}
	}
	return min(sherpaMinPiece, len(samples)/2) + (at+window/2)*step
}

func writeWav(path string, samples []int16) error {
	var b bytes.Buffer
	size := uint32(2 * len(samples))
	b.WriteString("RIFF")
	_ = binary.Write(&b, binary.LittleEndian, 36+size)
	b.WriteString("WAVEfmt ")
	_ = binary.Write(&b, binary.LittleEndian, struct {
		Size             uint32
		Format, Channels uint16
		Rate, Bytes      uint32
		Block, Bits      uint16
	}{16, 1, 1, sherpaRate, 2 * sherpaRate, 2, 16})
	b.WriteString("data")
	_ = binary.Write(&b, binary.LittleEndian, size)
	_ = binary.Write(&b, binary.LittleEndian, samples)
	return os.WriteFile(path, b.Bytes(), 0600)
}

// heard is what the program prints for one piece.
type heardPiece struct {
	Timestamps []float64 `json:"timestamps"`
	Durations  []float64 `json:"durations"`
	Tokens     []string  `json:"tokens"`
	LogProbs   []float64 `json:"ys_log_probs"`
}

func (s *SherpaAdapter) run(ctx context.Context, args []string, pieces []piece) ([]interfaces.TranscriptWord, error) {
	args = append([]string{"-n", "5", s.program}, args...)
	for _, p := range pieces {
		args = append(args, p.path)
	}
	cmd := exec.CommandContext(ctx, "nice", args...)
	var out, problem bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &problem
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		text := problem.String()
		return nil, fmt.Errorf("parakeet failed: %w: %s", err, text[max(0, len(text)-1500):])
	}
	var results []heardPiece
	for _, line := range strings.Split(out.String(), "\n") {
		if line = strings.TrimSpace(line); !strings.HasPrefix(line, "{") {
			continue
		}
		var h heardPiece
		if err := json.Unmarshal([]byte(line), &h); err != nil {
			return nil, fmt.Errorf("parakeet gave an answer that cannot be read: %w", err)
		}
		results = append(results, h)
	}
	if len(results) != len(pieces) {
		return nil, fmt.Errorf("parakeet answered %d of %d pieces", len(results), len(pieces))
	}
	var words []interfaces.TranscriptWord
	for i, h := range results {
		words = append(words, h.words(pieces[i].start)...)
	}
	return words, nil
}

// words puts the pieces of words together. The score is how sure the model was of the
// least certain piece.
func (h heardPiece) words(offset float64) []interfaces.TranscriptWord {
	var words []interfaces.TranscriptWord
	space := false // numbers have their space as a token of its own
	for i, token := range h.Tokens {
		if i >= len(h.Timestamps) {
			break
		}
		token = strings.ReplaceAll(token, "▁", " ")
		text := strings.TrimSpace(token)
		start, end, score := h.Timestamps[i]+offset, h.Timestamps[i]+offset, 1.0
		if i < len(h.Durations) {
			end += h.Durations[i]
		}
		if i < len(h.LogProbs) {
			score = math.Exp(min(0, h.LogProbs[i]))
		}
		if text == "" {
			space = true
			continue
		}
		if space || strings.HasPrefix(token, " ") || len(words) == 0 {
			words = append(words, interfaces.TranscriptWord{Start: start, End: end, Word: text, Score: score})
			space = false
			continue
		}
		w := &words[len(words)-1]
		w.Word += text
		if isPunctuation(text) { // its time is the pause after the word, and it says nothing about the word
			continue
		}
		w.End, w.Score = max(w.End, end), min(w.Score, score)
	}
	for i := range words { // the model gives a word at least one step of 80 ms
		words[i].End = max(words[i].End, words[i].Start+0.08)
		if i+1 < len(words) {
			words[i].End = min(words[i].End, max(words[i+1].Start, words[i].Start+0.02))
		}
	}
	return words
}

func isPunctuation(text string) bool { return strings.Trim(text, ".,?!;:-'\"") == "" }

// sentences cuts the words where a sentence ends or a long pause begins.
func sentences(words []interfaces.TranscriptWord) []interfaces.TranscriptSegment {
	var list []interfaces.TranscriptSegment
	from := 0
	for i, w := range words {
		last := i == len(words)-1
		ends := strings.ContainsAny(w.Word[len(w.Word)-1:], ".?!") || (i-from >= longSentence && strings.HasSuffix(w.Word, ","))
		if !last && !ends && words[i+1].Start-w.End < sentenceGap {
			continue
		}
		list = append(list, Sentence(words[from:i+1]))
		from = i + 1
	}
	return list
}

// Sentence makes one segment of words.
func Sentence(words []interfaces.TranscriptWord) interfaces.TranscriptSegment {
	return interfaces.TranscriptSegment{
		Start: words[0].Start, End: words[len(words)-1].End, Text: joined(words), Speaker: words[0].Speaker,
	}
}
