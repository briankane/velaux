import React from 'react';

import type { WorkflowMode, WorkflowStep } from '@velaux/data';
import type { ExpressionContext } from '../components/UISchema';
import type { StepProblem } from '../components/WorkflowStudio/condition';
import type { ExpressionVariable } from '../extends/ExpressionEditor/completion';

export interface UISchemaContextState {
  appName?: string;
  appNamespace?: string;
  projectName?: string;
  envName?: string;
}

export const UISchemaContext = React.createContext<UISchemaContextState>({});

export type WorkflowData = {
  alias?: string;
  name: string;
  description?: string;
  createTime?: string;
  steps: WorkflowStep[];
  mode: WorkflowMode;
  subMode: WorkflowMode;
};

type workflowContext = {
  appName?: string;
  projectName?: string;
  workflow?: WorkflowData;
  // expressions is what the steps can read where no application says.
  expressions?: ExpressionContext;
  // conditions is how the ifs of the steps are suggested and checked, where they are. filled is what $( ) reads where KubeVela
  // fills it in before the steps run.
  conditions?: {
    filled?: ExpressionVariable[];
    check: (steps: WorkflowStep[]) => Promise<StepProblem[]>;
  };
};

export const WorkflowContext = React.createContext<workflowContext>({});

type workflowEditContext = {
  steps?: WorkflowStep[];
  stepName?: string;
};

export const WorkflowEditContext = React.createContext<workflowEditContext>({});

// ProjectContext is the project of the application a view shows, whose own
// definitions come before the global ones of their name.
export const ProjectContext = React.createContext<string>('');
