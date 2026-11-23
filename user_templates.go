package main

// user_templates.go — user-defined SQL snippets. The built-in list stays
// immutable; the user's templates are persisted in settings and merged into
// the active list at startup and on every edit, so every path that offers a
// template (the picker and the prefix expansion at the caret) sees the same
// set.

import "strings"

// builtinTemplates is the immutable set of snippets that ship with the
// client. The active sqlTemplates slice is rebuilt from this on every edit;
// appending to the active slice instead would accumulate duplicates across
// saves and across models.
var builtinTemplates = append([]sqlTemplate(nil), sqlTemplates...)

// builtinTemplateCount is how many snippets ship with the client. It is the
// boundary between the built-ins and the user's in the merged list.
var builtinTemplateCount = len(builtinTemplates)

// allTemplates returns the active list: built-ins first, then the user's.
func (m *model) allTemplates() []sqlTemplate {
	out := make([]sqlTemplate, 0, builtinTemplateCount+len(m.settings.UserTemplates))
	out = append(out, builtinTemplates...)
	out = append(out, m.settings.UserTemplates...)
	return out
}

// refreshTemplates publishes the merged list to the package-level variable
// the expansion paths read. The built-ins are never overwritten: the shared
// slice is rebuilt from the immutable built-in definitions each time.
func (m *model) refreshTemplates() {
	merged := m.allTemplates()
	sqlTemplates = merged
}

// validateUserTemplate checks a user snippet before it can be stored. A
// prefix that is empty would match no word; a duplicate would shadow a
// built-in and make its behaviour a mystery; an empty body expands to
// nothing. Prefixes are compared case-insensitively, the way matching does.
func validateUserTemplate(t sqlTemplate) error {
	prefix := strings.TrimSpace(t.Prefix)
	if prefix == "" {
		return errTemplatePrefix
	}
	if strings.TrimSpace(t.Body) == "" {
		return errTemplateBody
	}
	for _, builtin := range builtinTemplates {
		if strings.EqualFold(builtin.Prefix, prefix) {
			return errTemplatePrefixTaken
		}
	}
	return nil
}

// saveUserTemplate adds or replaces one user snippet and persists the set.
// index == -1 appends; an existing index replaces that user template only —
// the built-ins can never be edited.
func (m *model) saveUserTemplate(index int, t sqlTemplate) error {
	if err := validateUserTemplate(t); err != nil {
		return err
	}
	if index < 0 || index >= len(m.settings.UserTemplates) {
		m.settings.UserTemplates = append(m.settings.UserTemplates, t)
	} else {
		m.settings.UserTemplates[index] = t
	}
	saveSettings(m.settings)
	m.refreshTemplates()
	return nil
}

// deleteUserTemplate removes one user snippet. Built-ins are not removable.
func (m *model) deleteUserTemplate(index int) {
	if index < 0 || index >= len(m.settings.UserTemplates) {
		return
	}
	m.settings.UserTemplates = append(
		m.settings.UserTemplates[:index], m.settings.UserTemplates[index+1:]...)
	saveSettings(m.settings)
	m.refreshTemplates()
}

// isUserTemplate reports whether the merged-list index is a user snippet —
// the dialog only offers to edit and delete those.
func (m *model) isUserTemplate(index int) bool {
	return index >= builtinTemplateCount && index < len(sqlTemplates)
}

// userTemplateIndex maps a merged-list index to the settings slice index.
func (m *model) userTemplateIndex(index int) int {
	return index - builtinTemplateCount
}

// Template validation errors, typed so callers can show a specific message.
type templateError string

func (e templateError) Error() string { return string(e) }

const (
	errTemplatePrefix      templateError = "前缀不能为空"
	errTemplateBody        templateError = "模板内容不能为空"
	errTemplatePrefixTaken templateError = "前缀与内置模板重复"
)
