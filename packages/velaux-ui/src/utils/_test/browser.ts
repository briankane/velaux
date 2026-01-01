// What modules of the UI read of a browser as they load, for tests that render a component in node. Rendering itself needs
// none of it. Import it before them.
import '@alifd/next';
import React from 'react';

const kept: Record<string, string> = { lang: 'en' };

const stand: Record<string, unknown> = {
  localStorage: { getItem: (k: string) => kept[k] ?? null, setItem: () => undefined, removeItem: () => undefined },
  location: { pathname: '/', search: '', hash: '', href: 'http://velaux/', origin: 'http://velaux', host: 'velaux' },
  history: { state: undefined, pushState: () => undefined, replaceState: () => undefined },
  navigator: { language: 'en', userAgent: 'node' },
  addEventListener: () => undefined,
  removeEventListener: () => undefined,
};

const g = global as any;
g.window = g.window || { ...stand };
g.localStorage = g.localStorage || stand.localStorage;

// Components import their styles, which node cannot read.
require.extensions['.less'] = () => undefined;

// Nothing is laid out here, and the server renderer warns of each layout effect it leaves out.
(React as any).useLayoutEffect = React.useEffect;
