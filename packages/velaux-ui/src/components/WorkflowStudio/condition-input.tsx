import { Input, Radio } from '@alifd/next';
import React, { useContext, useMemo, useState } from 'react';

import type { ExpressionStep, WorkflowStep } from '@velaux/data';

import { WorkflowContext, WorkflowEditContext } from '../../context';
import ExpressionEditor from '../../extends/ExpressionEditor';
import type { ExpressionEnv } from '../../extends/ExpressionEditor';
import i18n from '../../i18n';
import type { ConditionMode } from './condition';
import {
  conditionMode,
  problemOf,
  readableSteps,
  stepsToCheck,
  suggestCondition,
  switchCondition,
  unfinished,
} from './condition';

type Props = {
  value?: string;
  onChange?: (value: string) => void;
  // appName is the application whose workflow this is; without one, as in a
  // pipeline, an if is CUE only.
  appName?: string;
  scope?: ExpressionStep;
  env?: ExpressionEnv;
};

// CheckedCondition edits an if where its page can check one: with what it can read suggested, and what KubeVela would say
// against it below.
const CheckedCondition = (props: { value?: string; onChange: (value: string) => void }) => {
  const { conditions, workflow } = useContext(WorkflowContext);
  const { steps, stepName } = useContext(WorkflowEditContext);
  const [issue, setIssue] = useState<string>();
  const mode = workflow?.mode;
  const cue = useMemo(
    () => ({
      suggest: (before: string) => {
        const { items, replace } = suggestCondition(
          before,
          readableSteps(steps || [], stepName, mode),
          conditions?.filled
        );
        return {
          items: items.map((s) => ({ ...s, documentation: s.documentation && i18n.t(s.documentation).toString() })),
          replace,
        };
      },
      check: async (value: string) =>
        value.trim() && !unfinished(value)
          ? problemOf(
              (await conditions?.check(stepsToCheck(steps || [], stepName, value) as WorkflowStep[])) || [],
              stepName
            )
          : undefined,
    }),
    [conditions, steps, stepName, mode]
  );
  return (
    <div className="condition-input">
      <ExpressionEditor
        appName=""
        surface="workflowstep"
        cue={cue}
        value={props.value}
        onChange={props.onChange}
        onIssue={setIssue}
      />
      {issue && <div className="condition-input-issue">{issue}</div>}
    </div>
  );
};

// ConditionInput edits a step's if: as CUE, as it always was, or as one $( )
// expression that must give a bool, checked as it is written. It opens in the
// mode its value is in, and an if is saved exactly as written in either.
export const ConditionInput = (props: Props) => {
  const { value, onChange, appName, scope, env } = props;
  const { conditions } = useContext(WorkflowContext);
  const [mode, setMode] = useState<ConditionMode>(conditionMode(value));
  // An expression is on offer where the application reads them, and kept
  // wherever an if already is one.
  const offered = !!appName && ((!!env?.enabled && !!env?.optedIn) || mode === 'expression');
  const change = (v: string) => onChange && onChange(v);
  const switchTo = (to: ConditionMode) => {
    if (to !== mode) {
      setMode(to);
      change(switchCondition(value, to));
    }
  };
  if (conditions) {
    return <CheckedCondition value={value} onChange={change} />;
  }
  return (
    <div className="condition-input">
      {offered && (
        <Radio.Group
          shape="button"
          size="small"
          value={mode}
          onChange={(v) => switchTo(v as ConditionMode)}
          dataSource={[
            { value: 'cue', label: i18n.t('CUE').toString() },
            { value: 'expression', label: i18n.t('$( ) expression').toString() },
          ]}
        />
      )}
      {offered && mode === 'expression' ? (
        <ExpressionEditor
          appName={appName || ''}
          surface="workflowstep"
          kind="boolean"
          step={scope}
          env={env}
          value={value}
          onChange={change}
        />
      ) : (
        <Input name="if" value={value} onChange={(v: string) => change(v)} />
      )}
      {offered && (
        <div className="condition-input-help">
          {mode === 'expression'
            ? i18n.t('A whole $( ) expression is a CEL condition and must give a bool').toString()
            : i18n.t('CUE, such as status.<step>.succeeded; a whole $( ) expression makes it CEL').toString()}
        </div>
      )}
    </div>
  );
};
