/**
 * The way back in after a session of the tablet gateway has ended (ADR 0079, point 3). The gateway
 * names its sign-in page on every 401; the local panel's hub never does.
 * @module core/sign-in-again
 */

const HEADER = 'X-AgentInk-Sign-In';

/** Show the offer after a 401 that names a sign-in page, and hide it once the hub answers again. */
export function offerSignIn(res) {
  const banner = document.getElementById('sign-in-banner');
  if (res.ok) {
    banner.hidden = true;
    return;
  }
  const page = res.status === 401 ? res.headers.get(HEADER) ?? '' : '';
  if (!/^\/[\w-]+$/.test(page)) return; // a page of this origin, nothing else
  document.getElementById('sign-in-link').href = page;
  banner.hidden = false;
}

/** Whether the offer is up. Polling would only bring more 401s; the event stream says when to load again. */
export const signInOffered = () => !document.getElementById('sign-in-banner').hidden;
