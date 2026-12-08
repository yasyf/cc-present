const host = window.CcPresent;
if (!host) {
  throw new Error('cc-present: window.CcPresent unavailable; a pack bundle loaded before the host installed it');
}
const React = host.React;

export default React;
export const { createElement, Fragment, useCallback, useEffect, useMemo, useRef, useState } = React;
