import './browser';

import { expect } from 'chai';
import React from 'react';
import { renderToStaticMarkup } from 'react-dom/server';

import PipelineGraph from '../../components/PipelineGraph';
import { text } from './render';

const step = (name: string, phase?: string, more = {}) => ({ id: name, name, type: 'x', phase, ...more } as any);

const draw = (steps: any[], more = {}) =>
  renderToStaticMarkup(
    React.createElement(PipelineGraph, {
      steps,
      mode: 'StepByStep',
      zoom: 0.5,
      onNodeClick: () => undefined,
      ...more,
    })
  );

const group = step('g', 'running', { type: 'step-group', subSteps: [step('inner', 'running')] });
const loop = (items: number, phase = 'running') =>
  step('l', 'running', {
    loop: { mode: 'DAG', items: Array.from({ length: items }, (_, i) => `i${i}`) },
    subSteps: [step('l-0', phase, { iteration: 0 })],
  });

describe('PipelineGraph', () => {
  it('scales on an element of its own, which dragging leaves alone', () => {
    expect(draw([step('a')])).to.match(/run-canvas[^>]*><div class="run-scale" style="transform:scale\(0.5\)"/);
  });

  it("opens what runs and shows each step's phase, for a page that asks for nothing else", () => {
    const html = draw([group, step('b')]);
    expect(text(html)).to.contain('inner').and.contain('Not started');
    expect(html).to.not.contain('step-marks').and.not.contain('selectable');
  });

  it('starts closed, and shows the badge and marks it is given, where asked', () => {
    const html = draw([group, step('b')], {
      startClosed: true,
      selectGroups: true,
      selected: 'g',
      badge: (s: any) => ({ tone: 'neutral', label: `badge of ${s.name}` }),
      marks: (s: any) => (s.name === 'b' ? 'marked' : null),
    });
    expect(text(html)).to.contain('badge of g').and.contain('badge of b').and.contain('marked');
    expect(html).to.not.contain('title="inner" class="step');
    expect(html).to.match(/step group [^"]*selectable selected/);
  });

  it('draws a loop item by item, and a long one as counts that do not open', () => {
    expect(text(draw([loop(3)]))).to.contain('i1');
    const long = draw([loop(21)]);
    expect(text(long)).to.contain('1 running').and.contain('20 not started').and.not.contain('i1');
    expect(long).to.not.contain('step-group-toggle');
  });
});
