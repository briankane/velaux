import { splitType } from './definitionVersion';

// A crate's definition is typed crate/line/name in an Application (KEP-2.20), but
// its object, which the definition routes take, is named crate-line-name.
const crateLine = /^v\d+(alpha\d+|beta\d+)?$/;

// definitionObject is the name of the definition object a type resolves to,
// without its pin. KubeVela shortens an object name past 253 characters with a
// hash, which this does not, so a crate type that long is not addressed here.
export function definitionObject(type?: string): string {
  const { name } = splitType(type);
  const parts = name.split('/');
  if (parts.length === 3 && parts.every((p) => p) && crateLine.test(parts[1])) {
    return parts.join('-');
  }
  return name;
}

// typeKey is a type with no slash, as a URL path segment or permission resource
// holds it: its object's name, and its pin if any.
export function typeKey(type?: string): string {
  const { version } = splitType(type);
  const object = definitionObject(type);
  return version ? `${object}@${version}` : object;
}

// typeShortName is a type's own name, without crate, line or pin, for a name a
// type gives by default.
export function typeShortName(type?: string): string {
  const { name } = splitType(type);
  return name.slice(name.lastIndexOf('/') + 1);
}
