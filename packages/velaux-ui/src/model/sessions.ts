import { assumeRole, endSessions, loadSessions } from '../api/sessions';
import type { Sessions } from '../api/sessions';
import { allProjects } from '../utils/currentProject';

// sessions is what the person may assume in the current project and the sessions they hold there.
const sessions: any = {
  namespace: 'sessions',
  state: {
    project: '',
    sessions: undefined,
    dialog: false,
    // changed counts opened and ended sessions, so pages reload what the person may do.
    changed: 0,
  },
  reducers: {
    set(state: any, { payload }: { payload: any }) {
      return { ...state, ...payload };
    },
  },
  effects: {
    *load({ payload }: { payload: string }, { call, put }: { call: any; put: any }) {
      if (!payload || payload === allProjects) {
        yield put({ type: 'set', payload: { project: '', sessions: undefined } });
        return;
      }
      yield put({ type: 'set', payload: { project: payload, sessions: undefined } });
      try {
        const result: Sessions = yield call(loadSessions, payload);
        yield put({ type: 'set', payload: { sessions: result } });
      } catch (e) {
        // A project with nothing to assume shows nothing.
      }
    },
    *assume(
      { payload }: { payload: { role: string; duration?: string; reason?: string }; callback?: () => void },
      { call, put, select }: { call: any; put: any; select: any }
    ) {
      const { project, changed } = yield select((s: any) => s.sessions);
      const result: Sessions = yield call(assumeRole, project, payload);
      yield put({ type: 'set', payload: { sessions: result, dialog: false, changed: changed + 1 } });
      yield put({ type: 'user/getLoginUserInfo' });
    },
    *end(_: any, { call, put, select }: { call: any; put: any; select: any }) {
      const { project, changed } = yield select((s: any) => s.sessions);
      const result: Sessions = yield call(endSessions, project);
      yield put({ type: 'set', payload: { sessions: result, changed: changed + 1 } });
      yield put({ type: 'user/getLoginUserInfo' });
    },
  },
};

export default sessions;
