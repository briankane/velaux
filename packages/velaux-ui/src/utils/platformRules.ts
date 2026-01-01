import type { PlatformRule } from '../api/tenantSettings';

// kindText is a kind as people say it, from Kind.version[.group], or *.<group> for every kind of the groups under it.
export function kindText(kind: string): string {
  return kind.startsWith('*.') ? `Any ${kind.slice(2)}` : kind.split('.')[0];
}

const any = (names?: string[]) => !names || names.length === 0 || names.includes('*');

// ruleLines say what a rule allows, each with its label. tenant stands in names held to the project's own Tenant.
export function ruleLines(rule: PlatformRule, tenant?: string): Array<{ label: string; text: string }> {
  const lines: Array<{ label: string; text: string }> = [];
  const own = rule.ownNames ? `, named ${tenant || '<tenant>'}-*` : '';
  const write = (rule.write || []).map(
    (w) => kindText(w.kind) + (any(w.names) ? own : `: ${(w.names || []).join(', ')}`)
  );
  if (write.length) {
    lines.push({ label: 'Write', text: write.join('; ') });
  }
  if (rule.read?.length) {
    lines.push({ label: 'Read', text: rule.read.map(kindText).join(', ') });
  }
  if (rule.namespaces?.length) {
    lines.push({ label: 'In', text: rule.namespaces.join(', ') });
  }
  if (rule.clusters?.length) {
    lines.push({ label: 'Clusters', text: rule.clusters.join(', ') });
  }
  return lines;
}

export const ruleTitle = (rule: PlatformRule) => rule.title || rule.name;

// ruleSummary is a rule's kinds in a few words, for beside its title.
export function ruleSummary(rule: PlatformRule): string {
  if (rule.kind === 'namespace') {
    return (rule.namespaces || []).join(', ');
  }
  const kinds = new Set([...(rule.write || []).map((w) => w.kind), ...(rule.read || [])].map(kindText));
  return kinds.size === 1 ? Array.from(kinds)[0] : `${kinds.size} Kinds`;
}
