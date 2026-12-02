import type { TypeRedirect } from '@velaux/data';

import { definitionObject } from './definitionType';
import { definitionPlaceQuery } from './definitionPlace';

// RedirectStatusIn is an env's status, as far as its redirected types go.
export interface RedirectStatusIn {
  envName: string;
  status?: { redirects?: TypeRedirect[] };
}

// RedirectShown is where a type is redirected: the definition replacing it,
// whether the Application's user is denied it, and the envs it holds in when
// the envs differ.
export interface RedirectShown {
  redirectedTo: string;
  denied: boolean;
  envs?: string[];
}

// redirectsFor is where KubeVela redirected the type of kind, as written, in
// each env reporting a status. Envs that agree are one entry; envs are named
// only where they do not all agree, an env with no redirect for the type
// counting as one that differs.
export function redirectsFor(statuses: RedirectStatusIn[] | undefined, kind: string, type: string): RedirectShown[] {
  const reporting = (statuses || []).filter((s) => s.status);
  const groups: Array<RedirectShown & { envs: string[] }> = [];
  reporting.forEach(({ envName, status }) => {
    const r = (status?.redirects || []).find((x) => x.kind === kind && x.type === type);
    if (!r) {
      return;
    }
    const denied = !!r.denied;
    const group = groups.find((g) => g.redirectedTo === r.redirectedTo && g.denied === denied);
    if (group) {
      group.envs.push(envName);
    } else {
      groups.push({ redirectedTo: r.redirectedTo, denied, envs: [envName] });
    }
  });
  const everywhere = groups.length === 1 && groups[0].envs.length === reporting.length;
  return groups.map((g) => (everywhere ? { redirectedTo: g.redirectedTo, denied: g.denied } : g));
}

// definitionTypeOfKind is the definition route's type for each kind.
const definitionTypeOfKind: Record<string, string> = {
  ComponentDefinition: 'component',
  TraitDefinition: 'trait',
  PolicyDefinition: 'policy',
  WorkflowStepDefinition: 'workflowstep',
  SourceDefinition: 'source',
};

// redirectLink is the page of the definition a type of kind is redirected to,
// found as the project's Applications find it.
export function redirectLink(kind: string, redirectedTo: string, project: string): string {
  const type = definitionTypeOfKind[kind] || 'component';
  return `/definitions/${type}/${definitionObject(redirectedTo)}/doc${definitionPlaceQuery({ project })}`;
}

// RedirectedForm is a form shown for the definition replacing the type
// written: from is the type as written, to the definition as Applications name it.
export interface RedirectedForm {
  from: string;
  to: string;
}

// redirectedForm says whether a definition's detail was found by a redirect,
// as the definition lookup reports it.
export function redirectedForm(
  detail: { name: string; type?: string; redirectedFrom?: string } | undefined
): RedirectedForm | undefined {
  if (!detail?.redirectedFrom) {
    return undefined;
  }
  return { from: detail.redirectedFrom, to: detail.type || detail.name };
}
