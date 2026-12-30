import test from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

import { createViewScheduler } from '../assets/core/view-scheduler.js';

const ASSETS_DIR = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '../assets');

test('createViewScheduler tracks dirty views with zero DOM globals and renders lazily', () => {
  assert.equal(typeof globalThis.document, 'undefined', 'scheduler unit test must run with zero DOM globals');

  const calls = [];
  const scheduler = createViewScheduler(
    ['village', 'world', 'missions', 'inbox', 'kanban'],
    {
      village: () => calls.push('village'),
      world: () => calls.push('world'),
      missions: () => calls.push('missions'),
      inbox: () => calls.push('inbox'),
      kanban: () => calls.push('kanban'),
    },
  );

  assert.equal(scheduler.isDirty('village'), false);
  assert.equal(scheduler.renderIfDirty('village'), false);
  assert.deepEqual(calls, []);

  // Mark selected views dirty; unknown views are ignored.
  scheduler.markDirty('village', 'missions', 'unknown-view');
  assert.equal(scheduler.isDirty('village'), true);
  assert.equal(scheduler.isDirty('missions'), true);
  assert.equal(scheduler.isDirty('world'), false);
  assert.equal(scheduler.isDirty('unknown-view'), false);

  // renderIfDirty renders only the requested view once and clears its dirty flag.
  assert.equal(scheduler.renderIfDirty('village'), true);
  assert.equal(scheduler.isDirty('village'), false);
  assert.equal(scheduler.isDirty('missions'), true);
  assert.deepEqual(calls, ['village']);

  // Calling renderIfDirty again on a clean view is a no-op.
  assert.equal(scheduler.renderIfDirty('village'), false);
  assert.deepEqual(calls, ['village']);

  // markAllDirty flags every registered view; renderActive renders only the active view and clears it.
  scheduler.markAllDirty();
  assert.equal(scheduler.isDirty('world'), true);
  assert.equal(scheduler.isDirty('inbox'), true);
  assert.equal(scheduler.isDirty('kanban'), true);

  assert.equal(scheduler.renderActive('kanban'), true);
  assert.equal(scheduler.isDirty('kanban'), false);
  assert.equal(scheduler.isDirty('world'), true);
  assert.equal(scheduler.isDirty('missions'), true);
  assert.deepEqual(calls, ['village', 'kanban']);

  // renderActive renders even when a view is already clean.
  assert.equal(scheduler.renderActive('kanban'), true);
  assert.deepEqual(calls, ['village', 'kanban', 'kanban']);

  // Unknown view returns false safely.
  assert.equal(scheduler.renderActive('nonexistent'), false);
});

test('app.js wires dirty-view scheduling, instant view switching, and WebGL pausing on Zen Mode', () => {
  const src = fs.readFileSync(path.join(ASSETS_DIR, 'app.js'), 'utf8');

  assert.match(
    src,
    /import\s*\{\s*createViewScheduler\s*\}\s*from\s*['"]\/assets\/core\/view-scheduler\.js['"]/,
    'app.js must import createViewScheduler from /assets/core/view-scheduler.js',
  );

  // switchView must pass skipAnimation: true unconditionally and avoid duplicate Zen exit renders.
  const switchMatch = src.match(/function switchView\([\s\S]*?\n\}/);
  assert.ok(switchMatch, 'switchView function not found in app.js');
  const switchBody = switchMatch[0];
  assert.match(switchBody, /skipAnimation:\s*true/, 'switchView must pass skipAnimation: true to transitionView');
  assert.match(switchBody, /exitZenMode\(\{[^}]*skipRender:\s*true/, 'switchView must pass skipRender: true when exiting Zen Mode');
  assert.match(switchBody, /villageCtrl\.setVisible\(/, 'switchView must update villageCtrl visibility');
  assert.match(switchBody, /scoutController\.setVisible\(/, 'switchView must update scoutController visibility');
  assert.match(switchBody, /missionsController\.setVisible\([^)]*render:\s*false/, 'switchView must avoid double-rendering missions');
  assert.equal(switchBody.includes('renderAllViews()'), false, 'switchView must not call unconditional renderAllViews()');

  // enterZenMode must pause WebGL views; exitZenMode must support skipRender.
  const enterZenMatch = src.match(/function enterZenMode\([\s\S]*?\n\}/);
  assert.ok(enterZenMatch, 'enterZenMode function not found in app.js');
  assert.match(enterZenMatch[0], /villageCtrl\.setVisible\(false\)/, 'enterZenMode must pause villageView');
  assert.match(enterZenMatch[0], /scoutController\.setVisible\(false\)/, 'enterZenMode must pause scoutController');

  const exitZenMatch = src.match(/function exitZenMode\([\s\S]*?\n\}/);
  assert.ok(exitZenMatch, 'exitZenMode function not found in app.js');
  assert.match(exitZenMatch[0], /skipRender\s*=\s*false/, 'exitZenMode must accept skipRender option');
  assert.match(exitZenMatch[0], /villageCtrl\.setVisible\(/, 'exitZenMode must restore villageCtrl visibility');
  assert.match(exitZenMatch[0], /scoutController\.setVisible\(/, 'exitZenMode must restore scoutController visibility');

  // renderWaitingViews and refreshInbox must mark hidden views dirty rather than eagerly rendering hidden views.
  const waitingMatch = src.match(/function renderWaitingViews\([\s\S]*?\n\}/);
  assert.ok(waitingMatch, 'renderWaitingViews not found in app.js');
  assert.equal(waitingMatch[0].includes('renderVillageView()'), false, 'renderWaitingViews must not unconditionally render hidden Village');
  assert.equal(waitingMatch[0].includes('renderInbox()'), false, 'renderWaitingViews must not unconditionally render hidden Inbox');
  assert.match(waitingMatch[0], /viewScheduler\.markDirty\(/, 'renderWaitingViews must mark affected views dirty');

  const refreshInboxMatch = src.match(/function refreshInbox\([\s\S]*?\n\}/);
  assert.ok(refreshInboxMatch, 'refreshInbox not found in app.js');
  assert.equal(refreshInboxMatch[0].includes('renderInbox();'), false, 'refreshInbox must not unconditionally render hidden Inbox');
  assert.match(refreshInboxMatch[0], /viewScheduler\.markDirty\(/, 'refreshInbox must mark affected views dirty');

  // renderAllViews must delegate to shared chrome + scheduler instead of eagerly rendering every view.
  const renderAllMatch = src.match(/function renderAllViews\([\s\S]*?\n\}/);
  assert.ok(renderAllMatch, 'renderAllViews not found in app.js');
  assert.match(renderAllMatch[0], /viewScheduler\.markAllDirty\(\)/, 'renderAllViews must mark all views dirty');
  assert.match(renderAllMatch[0], /viewScheduler\.renderActive\(/, 'renderAllViews must render only the active view');
  assert.equal(renderAllMatch[0].includes('renderKanban()'), false, 'renderAllViews must not eagerly render hidden Kanban');
  assert.equal(renderAllMatch[0].includes('renderPlans()'), false, 'renderAllViews must not eagerly render hidden Plans');

  // worldController.onChange must mark affected views dirty and render only the active view.
  const worldCtrlMatch = src.match(/const worldController = createWorldController\(\{[\s\S]*?\n\}\);/);
  assert.ok(worldCtrlMatch, 'worldController not found in app.js');
  assert.match(worldCtrlMatch[0], /viewScheduler\.markDirty\(/, 'worldController.onChange must mark affected views dirty');
  assert.match(worldCtrlMatch[0], /viewScheduler\.renderIfDirty\(state\.view\)/, 'worldController.onChange must render only active view');
  assert.equal(worldCtrlMatch[0].includes('renderVillageView()'), false, 'worldController.onChange must not eagerly render hidden Village');

  // applyTheme must mark village dirty and render it only when active and not in Zen Mode.
  const applyThemeMatch = src.match(/function applyTheme\([\s\S]*?\n\}/);
  assert.ok(applyThemeMatch, 'applyTheme not found in app.js');
  assert.match(applyThemeMatch[0], /viewScheduler\?\.markDirty\(['"]village['"]\)/, 'applyTheme must mark village dirty');
  assert.match(applyThemeMatch[0], /viewScheduler\?\.renderIfDirty\(['"]village['"]\)/, 'applyTheme must render village via scheduler when active');

  // storage listener must mark world & village dirty rather than eagerly rendering hidden views.
  const storageMatch = src.match(/window\.addEventListener\(['"]storage['"],[\s\S]*?\n  \}\);/);
  assert.ok(storageMatch, 'storage event listener not found in app.js');
  assert.match(storageMatch[0], /viewScheduler\.markDirty\(['"]world['"],\s*['"]village['"]\)/, 'storage listener must mark world & village dirty');
  assert.equal(storageMatch[0].includes('renderVillageView()'), false, 'storage listener must not eagerly render hidden Village');

  // langObserver must sync shared chrome, mark all dirty, and render only active view / Zen.
  const langMatch = src.match(/const langObserver = new MutationObserver\([\s\S]*?\n    \}\);/);
  assert.ok(langMatch, 'langObserver not found in app.js');
  assert.match(langMatch[0], /renderSharedChrome\(\)/, 'langObserver must refresh shared chrome');
  assert.match(langMatch[0], /viewScheduler\.markAllDirty\(\)/, 'langObserver must mark all views dirty');
  assert.match(langMatch[0], /viewScheduler\.renderIfDirty\(state\.view\)/, 'langObserver must render only active view');

  // hashchange must avoid duplicate renders and never call renderAllViews().
  const hashMatch = src.match(/window\.addEventListener\(['"]hashchange['"],[\s\S]*?\n  \}\);/);
  assert.ok(hashMatch, 'hashchange listener not found in app.js');
  assert.equal(hashMatch[0].includes('renderAllViews()'), false, 'hashchange must not call renderAllViews()');
  assert.match(hashMatch[0], /exitZenMode\(\{[^}]*skipRender:\s*true/, 'hashchange must skip redundant render when switching out of Zen Mode');
  assert.match(hashMatch[0], /viewScheduler\.renderIfDirty\(target\)/, 'hashchange must render target via scheduler');

  // spotlightInPanel must validate target before exiting Zen Mode and mark village dirty when changing project.
  const spotMatch = src.match(/const spotlightInPanel = async[\s\S]*?if \(targetType === 'spec'\)/);
  assert.ok(spotMatch, 'spotlightInPanel not found in app.js');
  const firstValidateIdx = spotMatch[0].indexOf('!RAIL_VIEWS.includes(view)');
  const firstExitZenIdx = spotMatch[0].indexOf('exitZenMode(');
  assert.ok(firstValidateIdx > 0 && firstExitZenIdx > firstValidateIdx, 'spotlightInPanel must validate view before calling exitZenMode');
  const entityValidateIdx = spotMatch[0].indexOf('SPOTLIGHT_ENTITY_TYPES.has(targetType)');
  const lastExitZenIdx = spotMatch[0].lastIndexOf('exitZenMode(');
  assert.ok(entityValidateIdx > 0 && lastExitZenIdx > entityValidateIdx, 'spotlightInPanel must validate entity targetType before calling exitZenMode');
  assert.match(spotMatch[0], /state\.activeVillageProject = targetProject;\s*viewScheduler\.markDirty\(['"]village['"]\)/, 'spotlightInPanel must mark village dirty when switching activeVillageProject');

  // stewardController.navigate must mark views dirty when project changes and delegate Zen exit to switchView().
  const navMatch = src.match(/navigate:\s*async\s*\(\{[^}]*\}\)\s*=>\s*\{[\s\S]*?\n    \},/);
  assert.ok(navMatch, 'stewardController.navigate not found in app.js');
  assert.match(navMatch[0], /renderSharedChrome\(\)/, 'navigate must update shared chrome on project change');
  assert.match(navMatch[0], /viewScheduler\.markAllDirty\(\)/, 'navigate must mark all views dirty on project change');
  assert.equal(navMatch[0].includes('exitZenMode('), false, 'navigate must delegate Zen exit to switchView() after RAIL_VIEWS validation');
});
