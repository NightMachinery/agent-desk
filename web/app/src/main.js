import { mount } from 'svelte';
import './app.css';
import App from './App.svelte';
import { failed } from './lib/errors.svelte.js';
import { pageError } from './lib/pageerror.js';

// A bug in the page that nothing caught still shows, in the error sheet
// with Copy log: never a press that silently does nothing.
window.addEventListener('error', (e) => {
  const err = pageError(e.error ?? e.message, e.filename);
  if (err) failed(err, 'finish that: the page hit a bug');
});
window.addEventListener('unhandledrejection', (e) => {
  const err = pageError(e.reason);
  if (err) failed(err, 'finish that: the page hit a bug');
});

mount(App, { target: document.getElementById('app') });

// Installable as an app; the worker caches only its offline page (public/sw.js).
if ('serviceWorker' in navigator && window.isSecureContext) {
  navigator.serviceWorker.register('./sw.js').catch(() => {});
}
