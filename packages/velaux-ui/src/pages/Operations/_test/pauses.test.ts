import '../../../utils/_test/browser';

import { expect } from 'chai';
import React from 'react';

import { markup, text } from '../../../utils/_test/render';
import { Paused, pausesOf } from '../pauses';
import { Leaves } from '../run';
import type { Offer } from '../types';

const condition = (message: string, status = 'True') => ({ type: 'TargetReconciliationSuspended', status, message });
const words = (html: string) => text(html).replace(/\s*\|\s*/g, ' ');
const component = 'component db in local, eu-1 is left as it is until Operation maintain-x7k2 is over';
const whole = 'the Application in local is left as it is until Operation restore is over';

describe('What an Operation has an application leave alone', () => {
  it('is a component or all of it, where, and for which Operation', () => {
    expect(pausesOf([condition(component)])).to.deep.equal([
      { component: 'db', clusters: ['local', 'eu-1'], operation: 'maintain-x7k2' },
    ]);
    expect(pausesOf([condition(`${component}; ${whole}`)])).to.deep.equal([
      { component: 'db', clusters: ['local', 'eu-1'], operation: 'maintain-x7k2' },
      { clusters: ['local'], operation: 'restore' },
    ]);
    expect(pausesOf([condition('the Application is left as it is until Operation once is over')])).to.deep.equal([
      { clusters: [], operation: 'once' },
    ]);
  });

  it('is nothing without the condition', () => {
    expect(pausesOf()).to.deep.equal([]);
    expect(pausesOf([condition(component, 'False')])).to.deep.equal([]);
    expect(pausesOf([{ type: 'AccessWithdrawn', status: 'True', message: component }])).to.deep.equal([]);
  });

  it('is said on its page, with a link to the Operation', () => {
    const show = (message: string) =>
      markup(React.createElement(Paused, { appName: 'shop', env: 'prod', conditions: [condition(message)] }));
    const html = show(component);
    expect(html).to.contain('/applications/shop/operations/prod/maintain-x7k2');
    expect(words(html)).to.contain('db in local, eu-1');
    expect(words(show(whole))).to.contain('The whole application in local');
    expect(words(show('something KubeVela says another way'))).to.contain('something KubeVela says another way');
    expect(markup(React.createElement(Paused, { appName: 'shop', env: 'prod' }))).to.equal('');
  });
});

describe('A template that has its target left alone', () => {
  const offer = (more: Partial<Offer>) =>
    ({ id: 'a', env: 'prod', name: 'a', impact: 'Safe', targets: [], ...more }) as Offer;
  const show = (more: Partial<Offer>, target?: string) =>
    words(markup(React.createElement(Leaves, { offer: offer(more), component: target })));

  it('says so before it is run', () => {
    expect(show({ suspendTargetReconciliation: true }, 'db')).to.contain('KubeVela leaves db as it is');
    expect(show({ suspendTargetReconciliation: true })).to.contain('KubeVela leaves the whole application as it is');
    expect(show({})).to.equal('');
  });
});
