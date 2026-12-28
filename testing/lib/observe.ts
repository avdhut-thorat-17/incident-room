import type { Page } from '@playwright/test';

export interface ScreenObservation {
  actor: string;
  observedAt: number;
  participants: string[];
  messages: string[];
  selectedDroneTab: string | null;
  videoLabel: string | null;
  videoBadgeText: string | null;
  droneMarkers: Array<{ ariaLabel: string; name: string; state: string }>;
  personMarkers: Array<{ ariaLabel: string; name: string; state: string }>;
  offlineBannerVisible: boolean;
}

/**
 * Observe ONLY what a real user/browser sees via the §2.5 accessibility contract.
 * Never reads product stores, source code, or backend internals.
 */
export async function observeScreen(page: Page, actor: string): Promise<ScreenObservation> {
  const observedAt = Date.now();
  return page.evaluate(
    ({ actorName, ts }) => {
      const partList = document.querySelector('[role="list"][aria-label="Participants"]');
      const participants = partList
        ? [...partList.querySelectorAll('li')].map((li) => (li.textContent ?? '').trim())
        : [];

      const msgLog = document.querySelector('[role="log"][aria-label="Messages"]');
      const messages = msgLog
        ? [...msgLog.children].map((el) => (el.textContent ?? '').trim()).filter(Boolean)
        : [];

      const selectedTab = document.querySelector('[role="tab"][aria-selected="true"]');
      const selectedDroneTab = selectedTab?.textContent?.trim() ?? null;

      const video = document.querySelector('video');
      const videoLabel = video?.getAttribute('aria-label') ?? null;
      const videoSection = video?.closest('section');
      const videoBadgeText = videoSection?.querySelector('header')?.textContent?.trim() ?? null;

      const parseMarker = (el: Element) => {
        const ariaLabel = el.getAttribute('aria-label') ?? '';
        const comma = ariaLabel.indexOf(',');
        const namePart = comma >= 0 ? ariaLabel.slice(0, comma) : ariaLabel;
        const state = comma >= 0 ? ariaLabel.slice(comma + 1).trim() : '';
        return { ariaLabel, name: namePart, state };
      };

      const droneMarkers = [...document.querySelectorAll('[aria-label^="drone "]')].map(parseMarker);
      const personMarkers = [...document.querySelectorAll('[aria-label^="person "]')].map(parseMarker);
      const offlineBannerVisible = /you are offline/i.test(document.body.innerText ?? '');

      return {
        actor: actorName,
        observedAt: ts,
        participants,
        messages,
        selectedDroneTab,
        videoLabel,
        videoBadgeText,
        droneMarkers,
        personMarkers,
        offlineBannerVisible,
      };
    },
    { actorName: actor, ts: observedAt },
  );
}
