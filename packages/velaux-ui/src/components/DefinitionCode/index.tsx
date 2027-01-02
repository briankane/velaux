import * as monaco from 'monaco-editor';
import React from 'react';

import type { Suggested } from '../../extends/ExpressionEditor/completion';
import { suggestIn } from '../../extends/ExpressionEditor/provider';
import defineTheme from '../DefinitionCode/theme';

type Props = {
  containerId: string;
  value?: string;
  readOnly?: boolean;
  language: string;
  fileUrl?: string;
  runtime?: any;
  id?: string;
  onChange?: (params: any) => void;
  onBlurEditor?: (value: string) => void;
  theme?: 'default' | 'hc-black';
  // suggest is what may come next after the text before the cursor on its line.
  suggest?: (before: string) => Suggested;
};

class DefinitionCode extends React.Component<Props> {
  editor?: monaco.editor.IStandaloneCodeEditor;
  stopSuggesting?: () => void;

  componentDidMount() {
    const {
      containerId,
      value = '',
      language,
      readOnly,
      onChange,
      onBlurEditor,
      fileUrl = `//b.txt`,
      theme = 'default',
    } = this.props;
    const container: any = document.getElementById(containerId);
    if (container) {
      container.innerHTML = '';
    }
    if (defineTheme) {
      monaco.editor.defineTheme('default', defineTheme as any);
      monaco.editor.setTheme('default');
    }
    const modelUri = monaco.Uri.parse(`${containerId}:${fileUrl}`);
    let model = monaco.editor.getModel(modelUri);
    if (!model) {
      model = monaco.editor.createModel(value, language, modelUri);
      model.setValue(value);
    }
    this.editor = monaco.editor.create(container, {
      value,
      language,
      readOnly,
      minimap: { enabled: false },
      automaticLayout: true,
      model,
      theme: theme,
    });
    // Monaco keeps one theme for the page, which expression editors set light;
    // a code editor takes its own back when focused.
    this.editor.onDidFocusEditorText(() => monaco.editor.setTheme(theme));
    const textModel: monaco.editor.ITextModel | null = this.editor.getModel();
    if (textModel) {
      if (onChange) {
        this.editor.onDidChangeModelContent(() => onChange(textModel.getValue()));
      }
      if (onBlurEditor) {
        this.editor.onDidBlurEditorText(() => {
          onBlurEditor(textModel.getValue());
        });
      }

      monaco.editor.setModelLanguage(textModel, language);
      if (this.props.suggest) {
        this.stopSuggesting = suggestIn(
          textModel,
          language,
          (before) => this.props.suggest?.(before) || { items: [], replace: 0 }
        );
      }
    }
  }

  componentWillReceiveProps(nextProps: Props) {
    const { language, value, runtime } = nextProps;
    if (language !== this.props.language || runtime !== this.props.runtime || value !== this.props.value) {
      const model = this.editor?.getModel();
      // Setting what is there already, as each key typed gives back, would move the cursor to the start.
      if (model && model.getValue() !== (value || '')) {
        model.setValue(value || '');
      }
    }
  }
  componentWillUnmount() {
    this.stopSuggesting?.();
    if (this.editor) {
      this.editor.dispose();
    }
  }
  shouldComponentUpdate() {
    return false;
  }

  render() {
    return null;
  }
}

export default DefinitionCode;
