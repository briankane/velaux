// `+ui:optionsFrom=configs:<template>[,<template>...]` offers the Configs made
// from any of the named ConfigTemplates.
const configsPrefix = 'configs:';

type Named = { name: string; alias?: string };

// configTemplates are the ConfigTemplates a configs source names.
export function configTemplates(source: string): string[] {
  if (!source.startsWith(configsPrefix)) {
    return [];
  }
  return source
    .substring(configsPrefix.length)
    .split(',')
    .map((t) => t.trim())
    .filter((t) => t !== '');
}

// mergeConfigs lists each Config once, in the order its template was named.
export function mergeConfigs(lists: Named[][]): Named[] {
  const seen = new Set<string>();
  const merged: Named[] = [];
  lists.forEach((list) =>
    list.forEach((c) => {
      if (!seen.has(c.name)) {
        seen.add(c.name);
        merged.push(c);
      }
    })
  );
  return merged;
}
