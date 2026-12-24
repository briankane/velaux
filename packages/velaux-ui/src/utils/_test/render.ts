import { MemoryRouter } from 'dva/router';
import React from 'react';
import { renderToStaticMarkup } from 'react-dom/server';

// markup is an element as the page first shows it, before anybody clicks.
export const markup = (element: React.ReactElement) =>
  renderToStaticMarkup(React.createElement(MemoryRouter, undefined, element));

const entities: Record<string, string> = { '&#x27;': "'", '&quot;': '"', '&lt;': '<', '&gt;': '>', '&amp;': '&' };

// text is what markup reads as, a bar between one element's words and the next's.
export const text = (html: string) =>
  html
    .replace(/<[^>]*>/g, '|')
    .replace(/&(#x27|quot|lt|gt|amp);/g, (e) => entities[e])
    .replace(/\s*\|[\s|]*/g, '|')
    .replace(/^\||\|$/g, '');
