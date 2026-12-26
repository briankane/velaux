import { expect } from 'chai';

import type { Polled } from '../polling';
import { createPoller } from '../polling';

const settled = () => new Promise((r) => setTimeout(r, 0));
const later = () => new Promise((r) => setTimeout(r, 12));

// polling polls answers in turn, repeating the last, until the data is 'over'.
const polling = (...answers: Array<string | { BusinessCode?: number }>) => {
  const seen: Array<Polled<string>> = [];
  const page = { visible: true, reads: 0 };
  const poller = createPoller<string>({
    load: async () => {
      const a = answers[Math.min(page.reads++, answers.length - 1)];
      if (typeof a === 'string') {
        return a;
      }
      throw a;
    },
    every: 5,
    going: (d) => d !== 'over',
    gone: (f) => f.code === 404,
    visible: () => page.visible,
    onChange: (s) => seen.push(s),
  });
  return { seen, page, poller };
};

describe('polling', () => {
  it('reads until nothing more can change', async () => {
    const { seen, page, poller } = polling('going', 'going', 'over');
    poller.read();
    await new Promise((r) => setTimeout(r, 60));
    expect(seen.map((s) => s.data)).to.deep.equal(['going', 'going', 'over']);
    expect(page.reads).to.equal(3);
  });

  it('keeps what it had when a read fails, and tries again', async () => {
    const { seen, poller } = polling('going', { BusinessCode: 500 }, 'over');
    poller.read();
    await new Promise((r) => setTimeout(r, 60));
    expect(seen).to.deep.equal([
      { data: 'going' },
      { data: 'going', failure: { code: 500, message: undefined } },
      { data: 'over' },
    ]);
  });

  it('drops what is gone, and stops', async () => {
    const { seen, page, poller } = polling('going', { BusinessCode: 404 });
    poller.read();
    await new Promise((r) => setTimeout(r, 60));
    expect(seen[seen.length - 1].data).to.equal(undefined);
    expect(page.reads).to.equal(2);
  });

  it('rests while the page is hidden, and reads as it comes back', async () => {
    const { page, poller } = polling('going');
    page.visible = false;
    poller.read();
    await later();
    expect(page.reads).to.equal(1);
    poller.shown();
    expect(page.reads).to.equal(2);
    poller.stop();
  });

  it('drops an answer a later read has overtaken, and any after it stops', async () => {
    const answers: Array<(v: string) => void> = [];
    const seen: string[] = [];
    const poller = createPoller<string>({
      load: () => new Promise((r) => answers.push(r)),
      every: 5,
      going: () => false,
      visible: () => true,
      onChange: (s) => seen.push(s.data!),
    });
    poller.read();
    poller.read();
    answers[1]('second');
    answers[0]('first');
    await settled();
    expect(seen).to.deep.equal(['second']);
    poller.read();
    poller.stop();
    answers[2]('third');
    await settled();
    expect(seen).to.deep.equal(['second']);
  });
});

describe('how often to poll', () => {
  it('may depend on what was last read', async () => {
    const rests: Array<string | undefined> = [];
    const answers = ['asked', 'over'];
    const poller = createPoller<string>({
      load: async () => answers.shift() || 'over',
      every: (d) => (rests.push(d), 1),
      going: (d) => d !== 'over',
      visible: () => true,
      onChange: () => undefined,
    });
    poller.read();
    await later();
    await settled();
    expect(rests).to.deep.equal(['asked']);
  });
});
