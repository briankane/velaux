import i18n from '../../i18n';
import type { Suggested } from './completion';

// translated is suggestions with what they say in the language of the page.
export const translated = ({ items, replace }: Suggested): Suggested => ({
  items: items.map((s) => ({ ...s, documentation: s.documentation && i18n.t(s.documentation).toString() })),
  replace,
});
