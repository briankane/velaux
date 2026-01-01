import * as monaco from 'monaco-editor';

import type { Suggested } from './completion';

// completions offers what suggested gives for the text before the cursor.
export const completions = (
  triggerCharacters: string[],
  suggested: (before: string, uri: string) => Suggested
): monaco.languages.CompletionItemProvider => ({
  triggerCharacters,
  provideCompletionItems: (model, position) => {
    const before = model.getValueInRange({
      startLineNumber: position.lineNumber,
      startColumn: 1,
      endLineNumber: position.lineNumber,
      endColumn: position.column,
    });
    const { items, replace } = suggested(before, model.uri.toString());
    const range = {
      startLineNumber: position.lineNumber,
      endLineNumber: position.lineNumber,
      startColumn: position.column - replace,
      endColumn: position.column,
    };
    const kinds = {
      field: monaco.languages.CompletionItemKind.Field,
      function: monaco.languages.CompletionItemKind.Function,
      method: monaco.languages.CompletionItemKind.Method,
      snippet: monaco.languages.CompletionItemKind.Snippet,
    };
    return {
      suggestions: items.map((item, i) => ({
        label: item.label,
        kind: kinds[item.kind],
        detail: item.detail,
        documentation: item.documentation,
        insertText: item.insertText,
        insertTextRules: item.snippet ? monaco.languages.CompletionItemInsertTextRule.InsertAsSnippet : undefined,
        sortText: String(i).padStart(3, '0'),
        // An item that also replaces the dot before it is matched against
        // the dot as well, or Monaco would filter it out.
        filterText: item.replaceBefore ? `.${item.label}` : undefined,
        range: item.replaceBefore ? { ...range, startColumn: range.startColumn - item.replaceBefore } : range,
      })),
    };
  },
});

// texts are what each open code editor suggests for the text before the cursor on its line, by model URI.
const texts = new Map<string, (before: string) => Suggested>();
const languages = new Set<string>();

// suggestIn has the editor of model suggest what suggested gives, until what it returns is called.
export function suggestIn(model: monaco.editor.ITextModel, language: string, suggested: (before: string) => Suggested) {
  if (!languages.has(language)) {
    languages.add(language);
    monaco.languages.registerCompletionItemProvider(
      language,
      completions(['.', '(', '$'], (before, uri) => texts.get(uri)?.(before) || { items: [], replace: 0 })
    );
  }
  const uri = model.uri.toString();
  texts.set(uri, suggested);
  return () => {
    texts.delete(uri);
  };
}
