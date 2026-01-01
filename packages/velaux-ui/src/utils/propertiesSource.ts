import type { PropertiesFrom } from '@velaux/data';

// PropertiesMode is how a config's properties are given: the template's form,
// its code, a Secret key holding them, or as they were saved, which nobody is shown.
export type PropertiesMode = 'native' | 'code' | 'secret' | 'kept';

const propertiesKey = 'properties';

// propertiesModes are the ways a config of the template may be given its
// properties. Only a ConfigTemplate's configs can read a Secret, and a
// sensitive template's only from one, which the hub writes where it keepsValues.
// kept is whether the config's are saved there already.
export function propertiesModes(
  template?: { legacy?: boolean; sensitive?: boolean; keepsValues?: boolean },
  kept?: boolean
): PropertiesMode[] {
  if (!template || template.legacy) {
    return ['native', 'code'];
  }
  if (template.sensitive) {
    if (!template.keepsValues) {
      return ['secret'];
    }
    return kept ? ['kept', 'native', 'code', 'secret'] : ['native', 'code', 'secret'];
  }
  return ['native', 'code', 'secret'];
}

// keptByHub is whether a config's properties are in the Secret the hub keeps them in.
export function keptByHub(config?: string, secretRef?: { name: string }): boolean {
  return !!config && secretRef?.name === `${config}-${propertiesKey}`;
}

// editable is whether a config may be opened to change: a sensitive one only where its properties come from a Secret,
// as they are never shown.
export function editable(config: { sensitive?: boolean; propertiesFrom?: PropertiesFrom }): boolean {
  return !config.sensitive || !!config.propertiesFrom;
}

// defaultSecretKey is the key offered first: properties, the one a config reads
// when it names none, else the Secret's first.
export function defaultSecretKey(keys: string[]): string {
  return keys.includes(propertiesKey) || keys.length === 0 ? propertiesKey : keys[0];
}

// propertiesRequest is the part of a config request that carries its properties.
export function propertiesRequest(
  mode: PropertiesMode,
  properties: any,
  secretRef?: { name: string; key?: string }
): { properties?: string; propertiesFrom?: PropertiesFrom } {
  if ((mode === 'secret' || mode === 'kept') && secretRef) {
    return { propertiesFrom: { secretRef } };
  }
  return { properties: JSON.stringify(properties) };
}
