package main

// aicompare.go — ask several models the same question and compare the
// answers.
//
// Navicat calls this "cross-model response comparison": run one prompt
// against more than one model and read the answers side by side, then adopt
// the best. It is cheap for us because the provider layer is already
// abstract — the only new thing is running N generations for one question and
// keeping them apart.
//
// The comparison is a snapshot, not a conversation: each result is one
// model's answer to the same prompt, and the winner can be pulled into the
// editor or into the conversation. Comparing is about CHOOSING, so the UI
// must make the difference visible rather than merge the answers.

import (
	"fmt"
	"sort"
	"strings"

	"github.com/vivaui/viva/ui"
)

// aiCompareEntry is one model's answer within a comparison.
type aiCompareEntry struct {
	Provider aiProviderKind
	Model    string
	SQL      string
	Raw      string
	Err      string
	Usage    aiUsage
	// Pending marks an answer still being generated: the panel shows the
	// model's row immediately, so the user sees progress per model rather
	// than one opaque spinner.
	Pending bool
}

// aiCompare is one side-by-side comparison.
type aiCompare struct {
	Question string
	Entries  []aiCompareEntry
}

// aiCompareKey identifies one model's generation inside a comparison. The
// gen makes a repeated comparison a fresh set of requests.
type aiCompareKey struct {
	provider aiProviderKind
	base     string
	model    string
	question string
	gen      int
}

// newAICompare starts a comparison with one pending row per model.
func newAICompare(question string, targets []aiModelTarget) *aiCompare {
	c := &aiCompare{Question: strings.TrimSpace(question)}
	for _, t := range targets {
		c.Entries = append(c.Entries, aiCompareEntry{
			Provider: t.Provider,
			Model:    t.Model,
			Pending:  true,
		})
	}
	return c
}

// aiModelTarget is one provider+model pair to compare.
type aiModelTarget struct {
	Provider aiProviderKind
	Model    string
	Base     string
}

// settle records a model's answer. The match is by provider AND model, so two
// models served by the same provider stay distinct, and a provider that
// answers twice for one model keeps the first result (a duplicate is a bug,
// not a second opinion).
func (c *aiCompare) settle(provider aiProviderKind, model string, res aiGenerateResult, err error) {
	for i := range c.Entries {
		e := &c.Entries[i]
		if e.Provider != provider || !strings.EqualFold(e.Model, model) {
			continue
		}
		if !e.Pending {
			return
		}
		e.Pending = false
		if err != nil {
			e.Err = firstLine(err.Error())
			return
		}
		e.SQL = res.SQL
		e.Raw = res.Response
		e.Usage = res.Usage
		return
	}
}

// done reports whether every model has answered.
func (c *aiCompare) done() bool {
	for _, e := range c.Entries {
		if e.Pending {
			return false
		}
	}
	return true
}

// succeeded returns the entries that produced SQL, in their original order.
func (c *aiCompare) succeeded() []aiCompareEntry {
	var out []aiCompareEntry
	for _, e := range c.Entries {
		if !e.Pending && e.Err == "" && e.SQL != "" {
			out = append(out, e)
		}
	}
	return out
}

// totalUsage sums the comparison's tokens, so the cost of asking N models is
// visible rather than a surprise on the bill.
func (c *aiCompare) totalUsage() aiUsage {
	var u aiUsage
	for _, e := range c.Entries {
		u.Add(e.Usage)
	}
	return u
}

// aiCompareLabel names one entry in the panel.
func aiCompareLabel(e aiCompareEntry) string {
	name := e.Model
	if name == "" {
		name = string(e.Provider)
	}
	switch {
	case e.Pending:
		return name + " · " + tr("生成中…")
	case e.Err != "":
		return name + " · " + tr("失败")
	case e.SQL == "":
		return name + " · " + tr("无 SQL")
	}
	return name
}

// aiCompareSummary describes a comparison in one line: how many models
// answered and what the total cost was.
func (c *aiCompare) summary() string {
	ok := len(c.succeeded())
	line := fmt.Sprintf(tr("%d 个模型 · %d 个给出 SQL"), len(c.Entries), ok)
	if usage := c.totalUsage().Text(); usage != "" {
		line += " · " + usage
	}
	return line
}

// identical reports whether the successful answers differ only in formatting.
// Identical answers mean the comparison has nothing to decide, and the UI
// should say so instead of making the user read N copies of one statement.
func (c *aiCompare) identical() bool {
	ok := c.succeeded()
	if len(ok) < 2 {
		return false
	}
	first := normalizeSQLForCompare(ok[0].SQL)
	for _, e := range ok[1:] {
		if normalizeSQLForCompare(e.SQL) != first {
			return false
		}
	}
	return true
}

// normalizeSQLForCompare collapses whitespace so two statements that differ
// only in formatting count as the same answer.
func normalizeSQLForCompare(sql string) string {
	return strings.Join(strings.Fields(sql), " ")
}

// sortCompareBySize orders the answered entries by statement length, which is
// a crude but honest "shortest / longest" view: it helps pick the concise
// answer without pretending to judge correctness.
func sortCompareBySize(c *aiCompare) {
	sort.SliceStable(c.Entries, func(i, j int) bool {
		a, b := c.Entries[i], c.Entries[j]
		if a.Pending != b.Pending {
			return !a.Pending
		}
		return len(a.SQL) < len(b.SQL)
	})
}

// aiCompareRunning reports whether the generation landing belongs to a
// comparison rather than to the single-answer panel.
func (m *model) aiCompareRunning() bool {
	return m.aiCompareActive && m.aiCompare != nil
}

// aiCompareRun starts a comparison. The models run SEQUENTIALLY through the
// one generation effect: an EffectState cancels the request in flight when a
// new key is declared, so firing several at once would cancel all but the
// last. Sequential is also kinder to rate limits, and the panel shows each
// row the moment it exists.
func (m *model) aiCompareRun(targets []aiModelTarget) {
	question := strings.TrimSpace(m.aiQuestion)
	if question == "" {
		m.toast.Show(tr("先写问题"), "", ui.ToastWarning)
		return
	}
	if len(targets) == 0 {
		m.toast.Show(tr("先选至少两个模型"), "", ui.ToastWarning)
		return
	}
	m.aiCompare = newAICompare(question, targets)
	m.aiCompareQueue = append([]aiModelTarget(nil), targets...)
	m.aiCompareOpen = true
	m.aiCompareActive = true
	m.aiCompareSeq++
	m.aiCompareGen = m.aiCompareSeq
	m.aiCompareQuestion = question
	// The schema block is computed ONCE: every model must see the same
	// context, or the comparison is not a comparison.
	m.aiCompareSchema, _ = aiSchemaContextForRefs(m.schemas, 60, nil)
	m.nextCompareModel()
	m.requestRepaint()
}

// nextCompareModel arms the next queued model, or stops when the queue is
// empty. Consent, the audit log and the retry policy all apply per model: a
// comparison is N ordinary generations, not a special path.
func (m *model) nextCompareModel() {
	if len(m.aiCompareQueue) == 0 {
		m.aiBusy = false
		m.requestRepaint()
		return
	}
	target := m.aiCompareQueue[0]
	m.aiCompareQueue = m.aiCompareQueue[1:]
	key := aiGenKey{
		provider: target.Provider,
		base:     target.Base,
		model:    target.Model,
		apiKey:   loadAIKey(),
		question: m.aiCompareQuestion,
		prompt:   aiPrompt(m.aiCompareQuestion, m.aiCompareSchema),
		gen:      m.aiCompareGen,
	}
	m.aiArmGeneration(key)
	m.aiBusy = true
	m.requestRepaint()
}

// aiCompareLanding records one comparison answer and starts the next model.
func (m *model) aiCompareLanding(res aiGenerateResult, err error) {
	c := m.aiCompare
	if c == nil {
		return
	}
	c.settle(m.aiGenKey.provider, m.aiGenKey.model, res, err)
	if len(m.aiCompareQueue) > 0 {
		m.nextCompareModel()
		return
	}
	m.aiBusy = false
	m.aiCompareActive = false
	m.requestRepaint()
}

// aiCompareFromForm builds the comparison targets from the dialog's model
// list: the configured model first, then the user's extra models — all served
// by the current provider, so no extra key or endpoint is needed.
func (m *model) aiCompareFromForm() {
	models := m.aiCompareModelChoices()
	if len(models) < 2 {
		m.toast.Show(tr("需要至少两个模型"),
			tr("在设置里填写 AICompareModels，或在模型框里换一个再看"), ui.ToastWarning)
		return
	}
	targets := make([]aiModelTarget, 0, len(models))
	for _, model := range models {
		targets = append(targets, aiModelTarget{
			Provider: m.aiProviderKind(),
			Base:     m.aiBaseURL(),
			Model:    model,
		})
	}
	m.aiCompareRun(targets)
}

// aiForkFromTurn starts a new branch at a turn index, keeping the current
// conversation intact. The caller swaps in the branch, so the user can follow
// a different line and still go back.
func (m *model) aiForkFromTurn(index int) {
	if m.aiHist == nil {
		return
	}
	branch := m.aiHist.forkAt(index)
	// Keep the current thread so the fork is not a one-way door.
	m.aiHistStack = append(m.aiHistStack, m.aiHist)
	m.aiHist = branch
	m.toast.Show(tr("已从该轮分叉"), tr("原会话已保留"), ui.ToastSuccess)
	m.requestRepaint()
}

// aiBackToPreviousBranch returns to the conversation a fork came from.
func (m *model) aiBackToPreviousBranch() {
	if len(m.aiHistStack) == 0 {
		return
	}
	m.aiHist = m.aiHistStack[len(m.aiHistStack)-1]
	m.aiHistStack = m.aiHistStack[:len(m.aiHistStack)-1]
	m.toast.Show(tr("已回到原会话"), "", ui.ToastSuccess)
	m.requestRepaint()
}

// closes the panel: comparing ends in CHOOSING.
func (m *model) aiCompareAdopt(e aiCompareEntry) {
	if e.SQL == "" {
		return
	}
	m.setEditorText(e.SQL)
	m.aiCompareOpen = false
	m.toast.Show(tr("已采用该模型的语句"), e.Model, ui.ToastSuccess)
	m.requestRepaint()
}
