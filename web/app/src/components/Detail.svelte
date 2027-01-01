<script>
  import { untrack } from 'svelte';
  import StaleMark from './StaleMark.svelte';
  import PauseAgain from './PauseAgain.svelte';
  import CopyIds from './CopyIds.svelte';
  import Choices from './Choices.svelte';
  import { splitChoices, markersAsText, choiceTexts } from '../lib/choicemarks.js';
  import { diag } from '../lib/tapdiag.js';
  import SecretGive from './SecretGive.svelte';
  import { tip } from '../lib/shortcuts.js';
  import { route, href, go, itemLink } from '../lib/route.svelte.js';
  import { post } from '../lib/api.js';
  import { act, change } from '../lib/pending.svelte.js';
  import { toast } from '../lib/toast.svelte.js';
  import { toastFloor } from '../lib/toastfloor.js';
  import { chooseSendCache, warmSendCache } from '../lib/cache.svelte.js';
  import { clearDraft, discardDrafts, hasDraft, itemDraftKeys, onDraftChange } from '../lib/drafts.js';
  import { pendingMessages, queueMessage } from '../lib/outbox.svelte.js';
  import { desk } from '../lib/desk.svelte.js';
  import { agentName, senderName, copy, deliverableURL, openLabel, openTarget, kindLabel, kindOf, sessionOf, short, slotName, titleOf, viaText } from '../lib/format.js';
  import Composer from './Composer.svelte';
  import FrozenDraft from './FrozenDraft.svelte';
  import Markdown from './Markdown.svelte';
  import Attachments from './Attachments.svelte';
  import FileSteps from './FileSteps.svelte';
  import { inlineAttachments, placeImages } from '../lib/md.js';
  import { hold, release } from '../lib/linger.svelte.js';
  import Icon from './Icon.svelte';
  import Thread from './Thread.svelte';
  import { FOCUS_EVENT, focusItem } from '../lib/focus.js';
  import { autoRead, countOpen, nav, navNext, notePath, position } from '../lib/nav.svelte.js';
  import { deliversSomething, opensDelivery } from '../lib/opens.js';
  import { ALL_CLEAR_KEY, clearText } from '../lib/moveon.js';
  import { arrival, arrivedAuto, cancelArrival, pageHas, settleArrival } from '../lib/arrival.js';
  import { back, movedOnFrom, peekNext } from '../lib/steps.js';
  import { ui } from '../lib/ui.svelte.js';
  import { ctx, keys, runCommand, syncMode } from '../lib/keys.svelte.js';
  import { askStatus, noteLabel, toldText, deferOff, DEFER_WHY, QUOTA_WHY } from '../lib/taskstatus.js';
  import ReopenForm from './ReopenForm.svelte';
  import DropWhy from './DropWhy.svelte';
  import ReplyingTo from './ReplyingTo.svelte';
  import { focusBoxIn, replyRef } from '../lib/replyto.js';
  import { off, WAIT_VOICE } from '../lib/why.js';
  import { failed } from '../lib/errors.svelte.js';
  import ScreenApprove from './ScreenApprove.svelte';
  import { whenLabel } from '../lib/screenat.js';

  // loading: {id, title} of the item being opened while item is null, so
  // the pane names what it is loading rather than showing the last one.
  let { item, error, loading = null, onchange } = $props();

  const it = $derived(item?.item);
  const e = $derived(it?.event);
  const kind = $derived(it ? kindOf(it) : '');
  const isQuestion = $derived(e?.kind === 'ask');
  // A question a newer one of the same key replaced (ask --key) is closed:
  // nothing is sent to its session, so it has no answer or message box.
  const retired = $derived(isQuestion && !!it?.superseded_by);
  const pending = $derived(pendingMessages([e?.id, it?.display_id, item?.thread_of], item?.thread));
  const answerQueued = $derived(pending.some((m) => m.kind === 'answer' && !m.blocked));
  const crumbs = $derived(
    item ? item.node.split('/').map((name, i, all) => ({ name, path: all.slice(0, i + 1).join('/') })) : [],
  );
  const sess = $derived(e ? sessionOf(e) : '');
  let choiceLines = $state('');
  let choiceCount = $state(0);
  let choiceWaits = $state(false); // a note above still waits on a recording
  // Where the options show while the question is open: at their markers in
  // the body ([[choice N]]), under the question's own message in a thread,
  // else below the message. The answer box stays at the bottom, with Back
  // to the options while none shows.
  let choicesBox = $state(/** @type {any} */ (null));
  let choicesInView = $state(true);
  // A retired question still shows its options where they were, frozen
  // with the user's picks and notes (Choices frozen).
  const choicesShown = $derived(!!e?.meta?.choices && isQuestion && retired && !item?.answered);
  const choicesOpen = $derived(!!e?.meta?.choices && isQuestion && !retired && !item?.answered && !answerQueued);
  const marked = $derived(!!e?.meta?.choices && splitChoices(e.body ?? '', e.meta.choices.questions.length).placed.size > 0);
  /** @type {{ sendNow: () => unknown, attach: (list: File[]) => void } | undefined} */
  let answerBox = $state();
  // An answer, message or response is shown inside its conversation, marked;
  // repeating its text above that would show it twice.
  const inThread = $derived(!!item?.thread_of && item.thread.some((t) => t.display_id === it?.display_id));
  const title = $derived.by(() => {
    if (!it) return '';
    const about = item.thread_title ? ` to “${item.thread_title}”` : '';
    if (e.kind === 'answer') return `Your answer${about}`;
    if (e.kind === 'reply' && !e.title) return item.thread_title ? `Your message about “${item.thread_title}”` : 'Your message';
    return titleOf(it);
  });
  const quick = $derived(
    !isQuestion || e.meta?.screen || e.meta?.secret || e.meta?.secret_use
      ? []
      : item.default
        ? [{ label: 'Go with the default', text: `Go ahead with your default: ${item.default}` }]
        : [{ label: 'Take your recommendation', text: 'Take your recommendation.' }],
  );

  // Opening an item reads it. Not a question: reading one dismisses it.
  // Nor a deliverable that offers something to open (lib/opens.js): that is
  // read once the user opens it (readOpened) or dismisses it.
  // Nor an item auto-navigation picked (arrival.js: the page's move-on, n
  // and N): that is read once the user acts on it or moves on. Nor one with
  // a draft (here or on the desk): it stays unread until the draft is sent
  // or discarded, and is read then. Nor one the cursor reached in visual mode: that selects rows
  // to act on, so they stay as they were until the action (not tracked, so
  // leaving visual mode reads nothing either).
  // Left before it loads, it never gets here: arrival.js reads it (pageHas).
  let draftTick = $state(0);
  $effect(() => onDraftChange(() => draftTick++));
  $effect(() => {
    void draftTick;
    if (it) pageHas(it.display_id);
    if (!it || isQuestion || !it.unread || it.deferred || autoRead.has(e.id)) return;
    if (untrack(() => keys.anchor)) return;
    if (hasDraft(it.display_id) || (it.draft && draftTick === 0)) return;
    if (waitsForOpen) return;
    if (arrival.id === it.display_id) {
      arrival.pending = true;
      arrival.event = e.id;
      return;
    }
    readNow();
  });

  // A read item listed only because of its draft: once the draft goes
  // (Discard, an emptied box, a send), its row is kept like one just read,
  // dimmed once you move on and gone after the linger time, instead of
  // dropping out at the next reload. Not a question: Needs you lists those.
  let draftSeen = { display: '', on: false };
  $effect(() => {
    void draftTick;
    if (!it) return;
    const display = it.display_id, on = hasDraft(display);
    const was = draftSeen.display === display && draftSeen.on;
    draftSeen = { display, on };
    if (was && !on && untrack(() => !it.unread && !isQuestion)) hold(e.id, display);
  });

  /** Mark the open item read, as opening it does (or another, by its full
   * and display ids). */
  function readNow(id = e.id, display = it.display_id) {
    autoRead.add(id);
    // Held first: the live stream can reload the list before this request
    // returns, and the row must not drop out meanwhile.
    hold(id, display);
    act([display], { unread: false }, [], () => post('read', { target: display }))
      .then(() => onchange())
      .catch(() => (autoRead.delete(id), release(id)));
  }

  // Re-clicking the open item's row (or focus-item) scrolls back to it.
  $effect(() => {
    const go = () => focusItem(inThread ? it.display_id : '', 'smooth');
    window.addEventListener(FOCUS_EVENT, go);
    return () => window.removeEventListener(FOCUS_EVENT, go);
  });

  /** Marks an entry of the conversation read: the open item as readNow
   * does, another one directly. Opening (auto) leaves a deferred one unread;
   * only Dismiss (manual) reads it. */
  function readEntry(display, manual = false) {
    const entry = item?.thread?.find((t) => t.display_id === display);
    if (!manual && (entry?.deferred || (display === it?.display_id && it.deferred))) return;
    if (display === it?.display_id) {
      if (!it.unread || (!manual && autoRead.has(e.id))) return;
      cancelArrival(display);
      return readNow();
    }
    act([display], { unread: false }, [], () => post('read', { target: display }))
      .then(() => onchange())
      .catch((err) => failed(err));
  }

  /** A deliverable waiting to be opened is read when the user opens what it
   * delivers: a click (or middle click) on such a link, or playing its audio
   * or video. A draft keeps it unread, as it keeps any item. */
  function readOpened(/** @type {Event} */ ev) {
    if (!waitsForOpen || !it?.unread || it.deferred || autoRead.has(e.id) || hasDraft(it.display_id)) return;
    if (ev.type === 'auxclick' && /** @type {MouseEvent} */ (ev).button !== 1) return;
    if (ev.type !== 'play' && !opensDelivery(ev.target)) return;
    cancelArrival(it.display_id);
    readNow();
  }

  // Every open counts as a view (api/seen), the page's own moves included:
  // auto-navigation goes to the items opened least, and an item shown but
  // not counted would be its next stop again. A reload of the same item
  // is not a new open.
  let counted = '';
  $effect(() => {
    const id = e?.id, display = it?.display_id;
    if (!id) counted = ''; // closed: opening it again is a new open
    if (!id || id === counted) return;
    counted = id;
    untrack(() => (countOpen(id, display), notePath(display, e.path)));
  });

  // Next and Previous are n and N (keymap.js, steps.js): Previous retraces
  // the items visited, read or not, else the one before in the list; Next
  // goes forward again along what Previous retraced, read or not, else to
  // the next open item, never one already read.
  const hasNext = $derived(!!peekNext(route.item, (id) => nav.order.includes(id), navNext));
  const hasPrev = $derived(!!route.item && (back.length > 0 || nav.order.indexOf(route.item) > 0));
  const pos = $derived(position(route.item));

  async function pin(on) {
    try {
      const display = it.display_id;
      await act([display], { pinned: on }, on ? [] : ['pinned'], () => post(on ? 'pin' : 'unpin', { id: display }));
      toast(on ? 'Pinned to the top.' : 'Unpinned.', 'ok');
      onchange();
    } catch (err) {
      failed(err);
    }
  }

  // Defer: listed under its section's Deferred, folded, read or not, until
  // undeferred or updated by its agent; opening never reads it, and
  // auto-navigation skips it.
  const canDefer = $derived(!!e && !item?.task && ['ask', 'tell', 'done', 'deliverable', 'set'].includes(e.kind));
  async function setDeferred(on) {
    const display = it.display_id;
    try {
      await act([display], { deferred: on }, [], () => post(on ? 'defer' : 'undefer', { id: display }));
      // Opening it read it; a deferred item is read only by hand, so that
      // read is undone.
      if (on && autoRead.has(e.id) && !it.unread) await post('unread', { id: display });
      const waits = isQuestion && !item.answered ? (e.level === 'blocked' ? ' The agent stays blocked until you answer.' : ' The agent goes ahead with its default unless you answer.') : '';
      toast(on ? `Deferred: folded under Deferred in its section until you undefer it.${waits}` : 'Back in its section.', 'ok', on ? 7000 : 3000,
        on ? { label: 'Undo', run: () => act([display], { deferred: false }, [], () => post('undefer', { id: display })).then(onchange, (err) => failed(err)) } : undefined);
      onchange();
    } catch (err) {
      failed(err);
    }
  }

  // Reopen asks first, in ReopenForm, what is still wrong.
  let reopening = $state('');
  // The thread entry the message box replies to, set by an entry's reply
  // button; none means the open item. It lasts until sent or cleared, and
  // never outlives the open item.
  let replyingTo = $state(/** @type {{ id: string, display: string, who: string, snippet: string } | null} */ (null));
  // The box being written in docks at the bottom, above Previous and Next,
  // so it stays in view while you scroll up to read: the one holding focus,
  // else the one last used while it holds a draft (or a reply to an entry).
  // An empty box left alone stays where it is. :focus-within docks at once,
  // so focusing a box never scrolls the page down to it.
  let answerActive = $state(false);
  let replyActive = $state(false);
  let focusedBox = $state('');
  let lastBox = $state('reply');
  let stepperH = $state(0);
  const dock = $derived.by(() => {
    if (focusedBox) return focusedBox;
    const live = { answer: answerActive, reply: replyActive || !!replyingTo };
    return live[lastBox] ? lastBox : live.reply ? 'reply' : live.answer ? 'answer' : '';
  });
  const boxFocus = (name) => ({
    onfocusin: () => { focusedBox = lastBox = name; },
    onfocusout: (/** @type {FocusEvent} */ ev) => {
      const to = ev.relatedTarget;
      if (!(to instanceof Node && /** @type {HTMLElement} */ (ev.currentTarget).contains(to))) focusedBox = '';
    },
  });
  $effect(() => {
    void route.item;
    replyingTo = null;
  });
  function replyToEntry(t) {
    replyingTo = t.event.id === e.id ? null : replyRef(t);
    focusBoxIn(null, syncMode);
  }
  // undefer is a reopen that says so.
  async function taskAct(action, note = '', id = it.display_id, media = []) {
    try {
      const res = await post('task', { action: action === 'undefer' ? 'reopen' : action, id, ...(note && { text: note }), ...(media.length && { media }) });
      const told = toldText(res);
      toast({ launch: 'Launched.', done: 'Marked done.', drop: 'Dropped.', defer: 'Deferred.', 'defer-quota': 'Deferred for quota.', undefer: 'Undeferred.', reopen: 'Reopened.', start: 'Marked started.' }[action] + told, 'ok', told ? 7000 : undefined);
      reopening = '';
      onchange();
    } catch (err) {
      failed(err);
      onchange();
    }
  }

  // What a screen decision did, for its toast: an approval while another
  // agent holds the screen queues the request rather than taking it over.
  const hm = (iso) => (iso ? new Date(iso).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' }) : '');
  function screenToast(res, how, host) {
    if (res.decision === 'queue') return `${how} approved it: ${agentName(res.after) || 'another agent'} holds the screen on ${host}${res.at ? ' until ' + hm(res.at) : ''}, so this agent goes next, when that hold ends.`;
    if (res.decision === 'deny') return 'Denied.';
    if (res.decision === 'schedule') return `${how} approved it for ${whenLabel(new Date(res.at), new Date())}: the agent gets the screen on ${host} then, and not before. Withdraw it from the strip above the list.`;
    return `${how} approved it: the agent has the screen on ${host}${res.until ? ' until ' + hm(res.until) : ''}.`;
  }
  // A decision can take seconds to come back: what it is about is read
  // before, and the page moves on only if it still shows that item (the
  // user may have opened another meanwhile).
  function decided(page, text) {
    if (route.item === page) moveOn(text);
    else toast(text, 'ok', 6000);
  }
  async function screenAct(action, at = '') {
    const page = route.item, host = e.meta.screen.host;
    try {
      const res = await post('screen', { action, id: it.display_id, ...(at ? { at } : {}) });
      decided(page, screenToast(res, 'You', host));
      onchange();
    } catch (err) {
      failed(err);
    }
  }

  // A request to use a secret (secret run): approving lets that agent use
  // it from then on, or runs this one command when each use needs
  // approval. A secret given (SecretGive) moves on too.
  async function secretAct(action) {
    const page = route.item;
    try {
      const res = await post('secret', { action, id: it.display_id });
      decided(page, action === 'deny' ? 'Denied.' : res.decision === 'grant' ? 'Approved: that agent may use it from now on.' : 'Approved for this one command.');
      onchange();
    } catch (err) {
      failed(err);
    }
  }
  function secretGiven(res, page) {
    const until = res.expires ? ` until ${new Date(res.expires).toLocaleString([], { weekday: 'short', hour: '2-digit', minute: '2-digit' })}` : ' until you revoke it';
    decided(page, `Given: kept in the Keychain on ${res.host}${until}.`);
    onchange();
  }

  // Once an item is dealt with (a question answered, approved, denied or
  // dismissed; any other item marked read, a deliverable's Dismiss and
  // Works included) or a message is sent in a conversation, move on: on a wide screen to the
  // next open item in auto-navigation's order (moveon.js), on a phone back
  // to the list. The toast's Back returns to it, and so does N: the move is
  // a step in n and N's history (steps.js), and the button names N's key.
  // Settings can keep either case on the item (ui.nextAfterQuestion,
  // ui.nextAfterMessage); then only the toast shows, with Undo when there
  // is one.
  const wide = () => typeof matchMedia === 'function' && matchMedia('(min-width: 901px)').matches;
  function moveOn(text, back = null, enabled = ui.nextAfterQuestion) {
    settleArrival(route.item); // acting on an arrival reads it
    // The last open item dealt with: say so beside the usual toast, with the
    // Tasks page one click away (n would open it).
    if (!navNext(route.item)) {
      const elsewhere = ctx.view()?.elsewhere ?? 0;
      const to = elsewhere ? { label: 'Everything', cmd: 'top', run: () => runCommand('top') } : { label: 'Tasks', cmd: 'next-open', run: () => go({ item: '', tasks: true }) };
      toast(clearText(route.path, elsewhere), elsewhere ? 'info' : 'ok', 6000, to, ALL_CLEAR_KEY);
    }
    if (!enabled) {
      toast(text, 'ok', 6000, back ? { label: 'Undo', run: back } : null);
      return;
    }
    const here = route.item;
    const next = wide() ? navNext(here) : '';
    movedOnFrom(here);
    arrivedAuto(next);
    setTimeout(() => go({ item: next }), 0); // after the composer has finished with its draft
    toast(text, 'ok', 6000, {
      label: back ? 'Undo' : 'Back',
      cmd: back ? 'undo' : 'prev-open', // N goes back without undoing
      run: () => {
        cancelArrival(next); // a glance, not a read
        if (back) back();
        go({ item: here });
      },
    });
  }

  // Discarding a draft is done with the item, like sending: move on the
  // same way, with Undo bringing the draft back here. It reads nothing by
  // itself: an item opening would have read is read then, by the effect
  // above, and a deliverable still waiting to be opened stays unread.
  function discarded(restore) {
    moveOn('Draft discarded.', restore, ui.nextAfterMessage);
  }

  // "Discard and mark read" (Mark read on an item with a draft) does read
  // it, deliverables waiting to be opened included, as Mark read does. The
  // ref is taken when it is offered, as the page may have moved on by the
  // click; the function returns what Undo runs with the draft back, which
  // leaves the item unread again.
  const discardRef = () => ({ id: e.id, display: it.display_id, unread: !!it.unread && !isQuestion });
  function readDiscarded({ id, display, unread }) {
    if (!unread) return () => {};
    cancelArrival(display);
    readNow(id, display);
    return () => {
      autoRead.delete(id);
      release(id);
      act([display], { unread: true }, [], () => post('unread', { id: display }))
        .then(() => onchange())
        .catch((err) => failed(err));
    };
  }
  // A box with something in it is about to be sent: ask now whether the
  // agent's cache is cold, so Send acts at once.
  $effect(() => {
    if (answerActive && e?.id) warmSendCache('answer', e.id);
  });
  $effect(() => {
    if (replyActive && e?.id) warmSendCache('reply', replyingTo?.id || e.id);
  });
  // A screen request answered in words: any answer approves it, and the
  // desk says what that did (granted until when, or queued), so the toast can.
  async function screenAnswer(text) {
    const page = route.item, host = e.meta.screen.host;
    try {
      const res = await post('screen', { action: 'answer', id: it.display_id, text });
      decided(page, screenToast(res, 'Your answer', host));
      onchange();
      return true;
    } catch (err) {
      failed(err);
      return false;
    }
  }
  async function answer(text, opts = {}) {
    if (e.meta?.screen) return screenAnswer(text);
    const { id } = e;
    const page = route.item;
    const choice = await chooseSendCache('answer', id);
    if (choice === 'cancel' || route.item !== page) return (diag('answer', { item: page, outcome: choice === 'cancel' ? 'cache cancel' : 'page moved' }), false);
    // The question looks answered at once: no Draft, and out of Needs you
    // unless the list keeps what you dealt with (Last hour).
    const shownAnswered = change([it.display_id], { answered: true, draft: false, unread: false, deferred: false }, route.hour ? [] : ['needs']);
    const queued = queueMessage('answer', { id, text, ...opts, ...(choice === 'compact' && { after_compaction: true }) }, id, { quiet: true, change: shownAnswered, box: 'answer:' + it.display_id });
    diag('answer', { item: page, outcome: queued ? 'queued' : 'refused', choice });
    if (!queued) shownAnswered.failed();
    if (queued) {
      clearDraft('choices:' + it.display_id);
      moveOn(`Answer to ${it.display_id} queued.`);
    }
    return queued;
  }
  async function reply(text, opts = {}) {
    // Answering a deliverable is done with it, as Works is: it is read too.
    const works = !!opts.read;
    if (!opts.read && !opts.prompt && kind === 'deliverable' && it.unread) opts = { ...opts, read: it.display_id };
    const to = (!opts.prompt && replyingTo?.id) || e.id;
    const page = route.item;
    const choice = await chooseSendCache('reply', to);
    if (choice === 'cancel' || route.item !== page) return false;
    // opts.read (Works) reads the deliverable with the message, in the same
    // write on the desk: shown read at once, unread again if it is refused.
    if (opts.read) hold(e.id, opts.read);
    const shownRead = opts.read ? change([opts.read], { unread: false }) : null;
    const queued = queueMessage('reply', { to, text, ...opts, ...(choice === 'compact' && { after_compaction: true }) }, to, { quiet: !!opts.read || ui.nextAfterMessage, change: shownRead, box: 'reply:' + it.display_id });
    if (!queued && opts.read) (shownRead.failed(), release(e.id));
    if (queued && to !== e.id) replyingTo = null;
    // Works is done with the item, as a read is: it moves on (or says so)
    // like Mark read; a message moves on as Settings say for messages.
    if (queued && opts.read) moveOn(works ? `Works sent on ${it.display_id}; marked read.` : `Message on ${it.display_id} queued; marked read.`);
    else if (queued && ui.nextAfterMessage) moveOn(`Message on ${it.display_id} queued.`, null, true);
    return queued;
  }
  async function mark(read) {
    if (read && !isQuestion && hasDraft(it.display_id)) {
      const ref = discardRef();
      toast('It has a draft, so it stays unread until you send or discard it.', 'info', 8000, {
        label: 'Discard and mark read',
        run: () => {
          const restore = discardDrafts(itemDraftKeys(ref.display));
          const unread = readDiscarded(ref);
          // Still on it: move on as Mark read does; else only the toast.
          if (route.item === ref.display) moveOn('Draft discarded; marked read.', () => (restore(), unread()));
          else toast('Draft discarded.', 'ok', 8000, { label: 'Undo', run: () => (restore(), unread()) });
        },
      });
      return;
    }
    cancelArrival(it.display_id); // the user said read or unread
    // Shown at once: a question read is dismissed, out of Needs you unless
    // Show: All lists the dismissed, and the page moves on without waiting.
    const display = it.display_id, eventId = e.id;
    const question = isQuestion; // the page may have moved on by the reply
    // Read by hand, it stays listed like a row read by opening (linger), so
    // it does not vanish from under the cursor and N (after d) comes back.
    const held = read && !question;
    if (held) hold(eventId, display);
    const patch = question ? { unread: !read, dismissed: read } : { unread: !read };
    const sent = act([display], patch, question && read && !route.all ? ['needs'] : [], () =>
      post(read ? 'read' : 'unread', read ? { target: display } : { id: display }));
    // Done with it, as after a question: move on (Settings, "after dealing
    // with an item"), Undo leaving it unread again.
    if (question && read)
      moveOn(
        `Dismissed: out of Needs you, still open. ${e.level === 'blocked' ? 'The agent stays blocked until you answer.' : 'The agent goes ahead with its default unless you answer.'}`,
        () => act([display], { unread: true, dismissed: false }, [], () => post('unread', { id: display })).then(onchange),
      );
    else if (read)
      moveOn(`${display} marked read.`, () => {
        release(eventId);
        act([display], { unread: true }, [], () => post('unread', { id: display }))
          .then(() => onchange())
          .catch((err) => failed(err));
      });
    try {
      await sent;
      if (question && !read) toast('Back in Needs you.', 'ok', 5000);
      else if (!read) toast('Marked unread.', 'ok');
      onchange();
    } catch (err) {
      if (held) release(eventId);
      failed(err);
    }
  }
  // A screen request's Ask, beside Answer: what is typed goes to the agent
  // as a message about the request, which stays open (Answer decides it).
  const asking = [
    { label: 'Ask', cmd: 'screen-ask', title: 'Send it to the agent as a message without deciding: the request stays open in Needs you', send: (t, opts) => reply(t, opts) },
  ];
  // A deliverable's Works, beside Send: the message starts "This worked.",
  // with anything typed after it, and the deliverable is read with it.
  const tried = [
    {
      label: 'Works',
      cmd: 'deliverable-works',
      title: 'Send with "This worked." in front (the box may be empty), and mark it read',
      wrap: (t) => (t ? `This worked.\n\n${t}` : 'This worked.'),
      send: (t, opts) => reply(t, { ...opts, read: it.display_id }),
    },
  ];
  const files = $derived(kind === 'deliverable' ? (item?.media ?? []).filter((m) => m.kind === 'file') : []);
  // The text may show attachments inline (`![caption](att:2)`, by their
  // place in item.media): those leave the list under it.
  const allMedia = $derived(item?.media ?? []);
  // Images the author did not place go where the text speaks of them.
  const body = $derived(placeImages(e?.body, allMedia, choiceTexts(e?.meta?.choices)));
  /** A question's body as text: its markers name their questions. */
  const bodyText = $derived(e?.meta?.choices ? markersAsText(body, e.meta.choices.questions) : body);
  const inlined = $derived(inlineAttachments([body, ...choiceTexts(e?.meta?.choices)], allMedia));
  const shownMedia = $derived((kind === 'deliverable' ? allMedia.filter((m) => m.kind !== 'file') : allMedia).filter((m) => !inlined.has(allMedia.indexOf(m))));
  const openURL = $derived(kind === 'deliverable' ? deliverableURL(e) : '');
  // What this page shows of it to open: in a thread, its text and inline
  // attachments are the thread's, so only the Open and download buttons count.
  const waitsForOpen = $derived(
    kind === 'deliverable' && deliversSomething(inThread ? { openURL, media: files } : { openURL, media: item?.media ?? [], body: e?.body ?? '' }),
  );
  const openHost = $derived(openURL ? openLabel(openURL) : '');
  // Telegram: the files offered for download go to the user's chat, from
  // this machine. Taking them that way reads the deliverable, as
  // downloading does.
  let toTelegram = $state(false);
  async function sendTelegram() {
    const display = it.display_id, id = e.id;
    toTelegram = true;
    try {
      const r = await post('telegram', { id: display });
      toast(r.note || 'Sent to Telegram.', 'ok');
      if (it?.display_id === display && waitsForOpen && it.unread && !it.deferred && !autoRead.has(id) && !hasDraft(display)) {
        cancelArrival(display);
        readNow();
      }
    } catch (err) {
      failed(err);
    } finally {
      toTelegram = false;
    }
  }
  async function copyText(text, what) {
    toast((await copy(text)) ? `${what} copied.` : text, 'ok');
  }
</script>

{#if error}
  <div class="pad">
    <button data-cmd="close" class="btn ghost back" onclick={() => go({ item: '' })}>← Back</button>
    <div class="empty">{error}</div>
  </div>
{:else if !item}
  <div class="pad" aria-busy="true">
    {#if loading}
      <div class="loading-head" role="status">
        <span class="faint mono">{loading.id}</span>
        {#if loading.title}<h1>{loading.title}</h1>{/if}
        <span class="faint">Loading…</span>
      </div>
    {/if}
    <div class="skeleton"></div>
  </div>
{:else}
  <article class="pad" style:--stepper-h={stepperH + 'px'}>
    <div class="toolbar">
      <button data-cmd="close" class="btn ghost back" onclick={() => go({ item: '' })} aria-label="Close" title={tip('Close', 'close')}>
        <svg width="16" height="16" viewBox="0 0 16 16"><path d="M10 3 5 8l5 5" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round" /></svg>
        <span class="back-label">Back</span>
      </button>
      <span class="chip {kind}">{kind === 'slot' ? `Slot · ${item.slot}` : kindLabel[kind]}</span>
      {#if isQuestion && item.answered}<span class="chip ok">Answered</span>{/if}
      {#if it.superseded_by}<a class="chip chip-link" data-cmd="open-replacement" href={href({ item: it.superseded_by })} title={`Superseded: open the newest version, ${it.superseded_by}`}>Superseded →</a>{/if}
      {#if it.dismissed}<span class="chip">Dismissed</span>{/if}
      {#if it.deferred}<span class="chip">Deferred</span>{/if}
      {#if it.unread}<span class="chip default">Unread</span>{/if}
      {#if item.task}<span class="chip" class:ok={item.task.state === 'done'}>{item.task.state}</span><StaleMark task={item.task} />{/if}
      <span class="spacer"></span>
      <button data-cmd="pin" class="btn ghost small iconbtn" class:on={it.pinned} aria-pressed={it.pinned} title={tip(it.pinned ? 'Unpin' : 'Pin to the top', 'pin')} onclick={() => pin(!it.pinned)}
        ><Icon name="pin" /></button
      >
      {#if canDefer}
        <button data-cmd="defer" class="btn ghost small iconbtn" class:on={it.deferred} aria-pressed={!!it.deferred} aria-label={it.deferred ? 'Undefer' : 'Defer'}
          title={tip(it.deferred ? 'Undefer: back in its section' : 'Defer: fold it under Deferred in its section, out of auto-navigation, until you undefer it', 'defer')} onclick={() => setDeferred(!it.deferred)}
          ><Icon name="defer" /></button
        >
      {/if}
      {#if !isQuestion && !item.task}
        <button data-cmd="read-toggle" class="btn ghost small iconbtn" title={tip(it.unread ? 'Mark read' : 'Mark unread', it.unread ? 'dismiss' : 'undismiss')} aria-label={it.unread ? 'Mark read' : 'Mark unread'} onclick={() => mark(!!it.unread)}
          ><Icon name={it.unread ? 'read' : 'unread'} /></button
        >
      {/if}
      <button data-copy data-cmd="copy-link" class="btn ghost small mono" title={tip('Copy a link to this item', 'copy-link')} onclick={() => copyText(itemLink(it.display_id), 'Link')}>{it.display_id}</button>
    </div>

    <h1 data-event={inThread ? undefined : it.display_id}>{title}</h1>

    <div class="meta">
      <nav class="crumbs">
        {#each crumbs as c, i (c.path)}
          {#if i}<span class="faint">/</span>{/if}
          <a href={href({ path: c.path, item: '', session: '', q: '' })} title={`Show ${c.path}`}>{c.name}</a>
        {/each}
      </nav>
      <span class="faint">·</span>
      <span>{it.age} ago</span>
      {#if e.host !== desk.host}<span class="faint">·</span><span class="remote">on {e.host}</span>{/if}
    </div>
    <div class="meta">
      {#if sess}
        {@const f = item.from}
        {#if f.model}
          <a data-cmd="session" class="who" href={href({ session: sess, item: route.item })}
            title={`${senderName(f)}: session ${short(sess)}${f.title ? ` (${f.title})` : ''}; click to show everything it wrote.`}>
            {senderName(f)}
          </a>
        {:else}
          <a data-cmd="session" class="who" href={href({ session: sess, item: route.item })} title="Show everything this session wrote">
            {agentName(f.agent)} · <span class="mono">{short(sess)}</span>
          </a>
        {/if}
      {/if}
      <CopyIds paseo={item.from?.paseo} resume={item.resume} />
    </div>

    {#if isQuestion && !item.answered && !retired && e.meta?.screen}
      <div class="task-bar">
        <span class="faint">Asks for the screen on {e.meta.screen.host} for {e.meta.screen.minutes ? `${e.meta.screen.minutes} min` : e.meta.screen.for}</span>
        <span class="spacer"></span>
        <ScreenApprove act={screenAct} lastAt={item.screen_last_at} />
      </div>
    {/if}
    {#if isQuestion && !item.answered && !retired && e.meta?.secret_use}
      {@const u = e.meta.secret_use}
      <div class="task-bar">
        <span class="faint">{#if u.why === 'each'}Asks to run the command above with secret <code>{u.name}</code> on {u.host}{:else}Asks to use secret <code>{u.name}</code> on {u.host}{/if}</span>
        <span class="spacer"></span>
        <button data-cmd="secret-approve" class="btn small primary" title={u.why === 'each' ? 'Run this one command with it' : 'Let this agent use it from now on, until it expires'} onclick={() => secretAct('approve')}>Approve</button>
        <button data-cmd="secret-deny" class="btn small" onclick={() => secretAct('deny')}>Deny</button>
      </div>
    {/if}
    {#if item.task}
      {@const t = item.task}
      <div class="task-bar">
        {#if t.type && t.type !== 'task'}<span class="chip {t.type === 'bug' ? 'blocked' : t.type === 'feature' ? 'default' : t.type === 'idea' ? 'notice' : ''}">{t.type}</span>{/if}
        {#if t.parent_display}<span class="faint">under <a class="mono" href={href({ item: t.parent_display })}>{t.parent_display}</a></span>{/if}
        {#each t.tags ?? [] as g (g)}<span class="faint mono">#{g}</span>{/each}
        <a class="faint" href={href({ path: e.path, item: '', tasks: true })} title={`The Tasks page of ${e.path}`}>Tasks of {e.path.split('/').at(-1)}</a>
        {#if t.priority}<span class="chip">p{t.priority}</span>{/if}
        {#if t.size}<span class="chip">{t.size}</span>{/if}
        {#if t.profile}<span class="chip mono">{t.profile}</span>{/if}
        {#if t.agent}<span class="faint mono" title="What launch_command printed, or the agent that started it">{t.agent}</span>{/if}
        <span class="spacer"></span>
        <span class="task-acts">
        {#if t.state === 'deferred' || t.state === 'later' || t.state === 'open'}
          <button data-cmd="task-start" class="btn small primary" {...off(tip('Start an agent on this task', 'task-start'), [!item.launch_ready, 'Set launch_command under [tasks] in config.toml first'])} onclick={() => taskAct('launch')}>Launch</button>
        {/if}
        {#if t.state !== 'done' && t.state !== 'dropped'}
          <button data-cmd="task-defer" class="btn small" {...off(tip(DEFER_WHY, 'task-defer'), [!!deferOff(t.state), deferOff(t.state)])} onclick={() => taskAct('defer')}>Defer</button>
          <button data-cmd="task-defer-quota" class="btn small" {...off(tip(QUOTA_WHY, 'task-defer-quota'), [!!deferOff(t.state, true), deferOff(t.state, true)])} onclick={() => taskAct('defer-quota')}>Defer for quota</button>
        {/if}
        {#if t.state === 'later' || t.state === 'deferred'}<button data-cmd="task-undefer" class="btn small" title={tip('Back to open', 'task-undefer')} onclick={() => taskAct('undefer')}>Undefer</button>{/if}
        {#if t.state === 'done' || t.state === 'dropped'}<button data-cmd="task-reopen" class="btn small" onclick={() => (reopening = it.display_id)}>Reopen</button>
        {:else}
          <button data-cmd="task-status" class="btn small" title={tip('Ask whoever works on it for a short executive summary of where it stands', 'task-status')} onclick={() => askStatus(e.id, it.display_id)}>Status</button>
          <button data-cmd="task-done" class="btn small" title={tip('Mark it done', 'task-done')} onclick={() => taskAct('done')}>Done</button>
          <span class="drop-split">
            <button data-cmd="task-drop" class="btn small ghost" title={tip('Drop it: not doing it (Reopen brings it back)', 'task-drop')} onclick={() => taskAct('drop')}>Drop</button>
            <DropWhy id={it.display_id} keyed ondrop={(note) => taskAct('drop', note)} />
          </span>
        {/if}
        </span>
      </div>
      {#if reopening === it.display_id && (t.state === 'done' || t.state === 'dropped')}
        <div class="reopen-box"><ReopenForm id={it.display_id} onreopen={(note, media) => taskAct('reopen', note, it.display_id, media)} oncancel={() => (reopening = '')} /></div>
      {/if}
      {#if t.note}<div class="task-note"><span class="faint">{noteLabel(t.state)}:</span> {t.note}</div>{/if}
    {/if}

    {#if e.meta?.pause_ended}<PauseAgain ended={e.meta.pause_ended} />{/if}

    {#if it.response && it.asked && !inThread}
      <div class="asked">
        <div class="asked-label">{it.asked_via === 'answer' ? 'Your answer' : 'You asked'}{it.asked_via === 'chat' ? ' in chat' : ''}</div>
        <Markdown text={it.asked} />
      </div>
    {/if}
    <div class="delivered" onclickcapture={readOpened} onauxclickcapture={readOpened} onplaycapture={readOpened}>
    {#if kind === 'deliverable'}
      <div class="deliver">
        <div class="deliver-get">
          {#if openURL}
            <a data-cmd="deliverable-open" class="btn primary big" href={openURL} {...openTarget(openURL)} title={openURL}
              ><Icon name="link" /> Open {openHost}</a
            >
          {:else if e.meta?.url}
            <span class="faint">Not offered to open: {e.meta.url} is neither a web address nor an app link.</span>
          {/if}
          {#each files as m (m.sha256)}
            {#if m.page}
              <a data-cmd="deliverable-open" class="btn big" class:primary={!openURL} href={'./' + m.page} target="_blank" rel="noopener" title={m.caption}
                ><Icon name="link" /> Open <span class="name">{m.name}</span></a
              >
            {/if}
            {#if m.url}
              <a data-cmd="deliverable-download" class="btn big" class:primary={!openURL && !m.page} href={'./' + m.url} download={m.name} title={m.caption}
                ><Icon name="download" /> <span class="name">{m.page ? 'Download' : m.name}</span> <span class="size">{m.size_text}</span></a
              >
            {:else}
              <span class="faint">{m.name}: {m.gone}</span>
            {/if}
          {/each}
          {#if desk.telegram && files.some((m) => m.url)}
            <button data-cmd="deliverable-telegram" class="btn big" disabled={toTelegram} onclick={sendTelegram}
              title={files.length > 1 ? 'Send its files to your Telegram chat' : 'Send the file to your Telegram chat'}
              ><Icon name="send" /> {toTelegram ? 'Sending…' : 'Telegram'}</button
            >
          {/if}
          <!-- Up here, beside Open, so a phone need not scroll to the message
               box to be done with it: read, and nothing sent to the agent. -->
          {#if it.unread}
            <button data-cmd="deliverable-dismiss" class="btn big" title={tip('Dismiss: mark it read without messaging the agent', 'deliverable-dismiss')} onclick={() => mark(true)}
              ><Icon name="read" /> Dismiss</button
            >
          {/if}
        </div>
        <!-- A caption names its file only when there are several to tell apart. -->
        {#each files.filter((m) => m.caption && m.caption !== m.name) as m (m.sha256)}
          <div class="caption">{#if files.length > 1}{m.name}: {/if}<Markdown text={m.caption} literalText /></div>
        {/each}
        {#each files as m (m.sha256)}<FileSteps steps={m.steps} name={files.length > 1 ? m.name : ''} />{/each}
        {#if it.superseded_by}
          <div class="faint">A newer one has replaced this: <a data-cmd="open-replacement" class="link" href={href({ item: it.superseded_by })}>{it.superseded_by}</a>.</div>
        {/if}
      </div>
    {/if}
    {#if item.replaces?.length}
      <div class="replaced faint">
        Replaces {#each item.replaces as r, i (r)}{i ? ', ' : ''}<a class="link" href={href({ item: r })}>{r}</a>{/each}: older {kind === 'deliverable' ? 'versions' : isQuestion ? 'questions' : 'reports'} of the same key{isQuestion ? ', closed unanswered' : ''}.
      </div>
    {/if}
    {#if it.superseded_by && kind !== 'deliverable'}
      <div class="replaced faint">
        {retired ? 'A newer question of the same key has replaced this one, unanswered' : 'A newer report of the same key has replaced this one'}:
        {#if retired}<span class="mono">{it.superseded_by}</span>{:else}<a data-cmd="open-replacement" class="link" href={href({ item: it.superseded_by })}>{it.superseded_by}</a>{/if}.
      </div>
    {/if}
    {#if !inThread}
      {#if (choicesOpen || choicesShown) && marked}{@render choicesHere(true)}
      {:else if e.body}<Markdown class="body" text={bodyText} media={allMedia} />{/if}
      <Attachments media={shownMedia} />
    {/if}
    </div>
    {#if item.subtasks?.length}
      {@const done = item.subtasks.filter((s) => s.state === 'done').length}
      <section class="subtasks">
        <h2>Subtasks <span class="faint">{done} of {item.subtasks.length} done</span></h2>
        <ul>
          {#each item.subtasks as s (s.display_id)}
            {@const over = s.state === 'done' || s.state === 'dropped'}
            <li class={s.state} data-event={s.display_id}>
              <button data-keys="none" class="box" class:on={s.state === 'done'} aria-label={`Mark ${s.display_id} done`}
                {...off('Mark it done', [over, `${s.state === 'done' ? 'Done' : 'Dropped'}: open it to reopen`])}
                onclick={() => taskAct('done', '', s.display_id)}>
                <svg width="12" height="12" viewBox="0 0 12 12" aria-hidden="true"><path d="m2.5 6.2 2.3 2.3 4.7-5" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" /></svg>
              </button>
              <a class="sub-title" href={href({ item: s.display_id })}>{s.event.title}</a>
              {#if s.state !== 'open'}<span class="chip" class:ok={s.state === 'done'} class:active={s.state === 'started'}>{s.state}</span>{/if}
              <span class="mono faint">{s.display_id}</span>
            </li>
          {/each}
        </ul>
      </section>
    {/if}

    {#if item.default}
      <div class="callout default"><strong>Default:</strong> {item.default}</div>
    {/if}
    {#if item.report}
      <div class="callout">
        <strong>Report:</strong> <span class="mono">{item.report}</span>
        <button data-keys="none" class="btn ghost small" data-copy onclick={() => copyText(item.report, 'Path')}>Copy</button>
      </div>
    {/if}
    {#if item.file}
      <details class="file" open>
        <summary><span class="mono">{item.file}</span></summary>
        {#if /\.(md|markdown)$/i.test(item.file)}<div class="file-md"><Markdown text={item.file_text} /></div>{:else}<pre>{item.file_text}</pre>{/if}
      </details>
    {/if}
    {#if item.superseded}
      <div class="callout">
        This text has since been replaced. <a class="link" href={href({ item: item.superseded })}>See the current one</a>.
      </div>
    {/if}

    {#if item.thread.length || pending.length}
      <div class="thread">
        {#if item.thread_of}
          <div class="thread-of faint">
            In the conversation
            {#if item.thread_title}about <a data-cmd="thread-root" href={href({ item: item.thread_of })}>{item.thread_title}</a>{:else}with <a href={href({ path: item.thread_of, item: '', session: '', q: '' })}>{item.thread_of}</a>{/if}
          </div>
        {:else}
          <div class="section-title">Conversation</div>
        {/if}
        <Thread entries={item.thread} {pending} current={item.thread_of ? it.display_id : ''} currentBody={(choicesOpen || choicesShown) && inThread ? threadQuestion : null} remoteLabel={item.target?.remote_label} replyingTo={replyingTo?.display ?? ''} onreply={item.target ? replyToEntry : null} onread={readEntry} />
      </div>
    {/if}

    {#if retired}
      <section class="act replaced-act">
        <span>Nothing is sent to this question’s session any more: answer the newer one.</span>
        <a data-cmd="open-replacement" class="btn small primary" href={href({ item: it.superseded_by })}>Open {it.superseded_by}</a>
      </section>
      {#if choicesShown && !inThread && !marked}
        <section class="act">{@render choicesHere(false)}</section>
      {/if}
      <FrozenDraft id={it.display_id} questions={e.meta?.choices?.questions ?? null} />
    {:else if isQuestion && !item.answered && !answerQueued}
      {#if e.meta?.secret}
        <section class="act">
          <SecretGive id={it.display_id} name={e.meta.secret.name} host={e.meta.secret.host} ongiven={secretGiven} />
        </section>
      {/if}
      {#if e.meta?.choices && !inThread && !marked}
        <section class="act">{@render choicesHere(false)}</section>
      {/if}
      <section class="act msgbox" class:after-choices={!!e.meta?.choices} class:dock={dock === 'answer'} {...boxFocus('answer')} use:toastFloor>
        {#if e.meta?.choices && !choicesInView}
          <!-- No focus on press: focusing it docks the box, which moves the
               button from under the finger before the click lands. -->
          <button data-cmd="choices-back" class="btn ghost small back-to-options" onmousedown={(ev) => ev.preventDefault()} onclick={() => choicesBox?.showOpen()}>↑ Back to the options</button>
        {/if}
        <Composer
          bind:this={answerBox}
          bind:active={answerActive}
          id="answer-box"
          draft={'answer:' + it.display_id}
          linked={e.meta?.choices ? ['choices:' + it.display_id] : []}
          voiceNode={['set', 'clear', 'link'].includes(e.kind) ? e.path.slice(0, e.path.lastIndexOf('/')) : e.path}
          label={e.meta?.choices ? 'A message with your answers (optional)' : e.meta?.secret ? 'Or answer in words' : 'Answer'}
          placeholder={e.meta?.choices ? 'Anything that is not about one question…' : e.meta?.secret ? 'Not the secret: that goes in the field above…' : 'Type your answer…'}
          compose={e.meta?.choices ? (t) => choiceLines + (t.trim() ? '\n\n' + t.trim() : '') : null}
          ready={!!e.meta?.choices && choiceCount > 0}
          wait={e.meta?.choices && choiceWaits ? WAIT_VOICE : ''}
          sendLabel="Answer"
          quick={e.meta?.choices ? [] : quick}
          hint={item.target ? viaText(item.target) : ''}
          target={item.target}
          send={answer}
          ondiscard={discarded}
          alongside={e.meta?.screen && item.target ? asking : []}
        />
        {#if e.meta?.screen}
          <!-- Again at the Answer box, where a decision is made. -->
          <div class="task-bar end-acts"><span class="spacer"></span><ScreenApprove act={screenAct} lastAt={item.screen_last_at} /></div>
        {/if}
      </section>
    {/if}

    {#if item.target && !retired}
      <section class="act msgbox" class:dock={dock === 'reply'} {...boxFocus('reply')} use:toastFloor>
        {#if replyingTo}
          <ReplyingTo to={replyingTo} back={it.display_id} oncancel={() => (replyingTo = null)} />
        {/if}
        <Composer
          id="reply-box"
          bind:active={replyActive}
          draft={'reply:' + it.display_id}
          voiceNode={['set', 'clear', 'link'].includes(e.kind) ? e.path.slice(0, e.path.lastIndexOf('/')) : e.path}
          label={replyingTo ? `Reply to ${replyingTo.display}` : `Message ${agentName(item.target.agent)}`}
          placeholder={replyingTo ? `Your reply about ${replyingTo.display}…` : isQuestion && !item.answered ? 'Or say something else to the agent…' : `Message ${agentName(item.target.agent)}…`}
          hint={replyingTo || (isQuestion && !item.answered) ? '' : viaText(item.target)}
          target={item.target}
          send={reply}
          ondiscard={discarded}
          alongside={kind === 'deliverable' ? tried : []}
        />
      </section>
    {/if}

    <div class="foot">
      {#if isQuestion && !item.answered && !retired && !e.meta?.screen}
        {#if it.dismissed}
          <button data-cmd="undismiss" class="btn small" onclick={() => mark(false)}>Back to Needs you</button>
        {:else}
          <button data-cmd="dismiss" class="btn small" title="Hide it from Needs you without answering. It stays open, and Show: All still lists it." onclick={() => mark(true)}>Dismiss without answering</button>
        {/if}
      {/if}
      {#if kindOf(it) === 'slot' && slotName(e) === 'velocity'}
        <button data-cmd="velocity-report" class="btn small" title={tip('Ask the agent for an executive report on its velocity, and whether the work is progressing well', 'velocity-report')} onclick={() => reply('', { prompt: 'velocity-report' })}>Ask for a velocity report</button>
      {/if}
      <a data-cmd="open-node" class="btn small" href={href({ path: item.node, item: '', session: '', q: '' })}>Open {item.node.split('/').slice(-1)[0]}</a>
    </div>

    <nav class="stepper" aria-label="Previous and next" bind:offsetHeight={stepperH} use:toastFloor>
      <button data-cmd="prev" class="btn small" {...off(tip('Previous: back along the items you visited', 'prev'), [!hasPrev, 'This is the first item in the list'])} onclick={() => runCommand('prev-open')}><Icon name="prev" size={14} /> Previous</button>
      {#if item.target && !retired && !dock}
        <!-- A phone: the message box sits at the end of a long item, so
             this opens it (docked, focused) from anywhere on the page. -->
        <button data-cmd="message" class="btn small msg-open" title={tip(`Message ${agentName(item.target.agent)}`, 'message')} onclick={() => runCommand('message')}><Icon name="message" size={14} /> Message</button>
      {/if}
      <span class="faint pos" class:with-msg={item.target && !retired && !dock}>{pos.at ? `${pos.at} of ${pos.of}` : ''}</span>
      <button data-cmd="next" class="btn small" {...off(tip('Next: forward to where Previous left, else the next open item', 'next'), [!hasNext, 'Nothing else is open'])} onclick={() => runCommand('next-open')}>Next <Icon name="next" size={14} /></button>
    </nav>
  </article>
{/if}

{#snippet choicesHere(withBody)}
  <Choices bind:this={choicesBox} frozen={retired} choices={e.meta.choices} body={withBody ? body : null} draft={'choices:' + it.display_id} voiceNode={e.path} media={allMedia}
    bind:lines={choiceLines} bind:count={choiceCount} bind:waiting={choiceWaits} bind:inView={choicesInView} onsubmit={() => answerBox?.sendNow()}
    onfiles={(list) => answerBox?.attach(list)} />
{/snippet}
{#snippet threadQuestion()}
  {#if marked}{@render choicesHere(true)}{:else}{#if e.body}<Markdown text={body} media={allMedia} />{/if}{@render choicesHere(false)}{/if}
{/snippet}

<style>
  /* Only listens for opens (readOpened); lays out as if absent. */
  .delivered {
    display: contents;
  }
  .deliver {
    display: flex;
    flex-direction: column;
    gap: 10px;
    margin: 14px 0;
    padding: 12px;
    border: 1px solid color-mix(in srgb, var(--deliverable) 40%, var(--line));
    border-radius: 10px;
    background: var(--deliverable-soft);
  }
  .deliver-get {
    display: flex;
    flex-wrap: wrap;
    gap: 8px;
  }
  /* A long file name wraps (at its hyphens where it can) rather than being
     clipped: names that differ only near the end, such as two builds of one
     app, stay tellable apart on a phone. */
  .deliver .big {
    display: inline-flex;
    align-items: center;
    gap: 7px;
    height: auto;
    min-height: 38px;
    padding: 8px 14px;
    font-size: 14px;
    line-height: 1.3;
    max-width: 100%;
    white-space: normal;
    text-align: left;
    text-decoration: none;
  }
  /* Left to shrink, the icon collapsed to nothing and left a blank gap. */
  .deliver .big :global(svg) {
    flex: none;
  }
  .deliver .name {
    min-width: 0;
    overflow-wrap: anywhere;
  }
  .deliver .size {
    flex: none;
    white-space: nowrap;
    opacity: 0.7;
    font-size: 12px;
  }
  .deliver .caption {
    color: var(--muted);
    overflow-wrap: anywhere;
  }
  .task-bar {
    display: flex;
    gap: 8px;
    align-items: center;
    flex-wrap: wrap;
    margin: 4px 0 12px;
  }
  .task-bar .spacer {
    flex: 1;
  }
  .reopen-box {
    margin: -4px 0 12px;
  }
  /* The task's buttons wrap as one group, not one by one. */
  /* Drop and its arrow (DropWhy) as one split button. */
  .drop-split {
    display: inline-flex;
  }
  .drop-split > .btn {
    border-top-right-radius: 0;
    border-bottom-right-radius: 0;
  }
  .drop-split :global(.why) {
    border-top-left-radius: 0;
    border-bottom-left-radius: 0;
    margin-left: -1px;
  }
  .task-acts {
    display: flex;
    flex-wrap: wrap;
    gap: 6px;
  }
  .pad {
    padding: max(12px, calc(env(safe-area-inset-top) - var(--toastbar-h, 0px))) 24px 0;
    max-width: 820px;
  }
  article.pad {
    display: flex;
    flex-direction: column;
    min-height: 100%;
    box-sizing: border-box;
  }
  .iconbtn {
    padding: 0 7px;
    color: var(--muted);
  }
  .iconbtn.on {
    color: var(--accent);
  }
  .asked {
    margin-top: 16px;
    padding: 8px 12px;
    border-left: 3px solid var(--response);
    background: var(--response-soft);
    border-radius: 0 8px 8px 0;
    font-size: 13.5px;
  }
  .asked-label {
    font-size: 11.5px;
    font-weight: 700;
    letter-spacing: 0.05em;
    text-transform: uppercase;
    color: var(--response);
    margin-bottom: 2px;
  }
  .stepper {
    position: sticky;
    bottom: 0;
    margin-top: auto;
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
    padding: 10px 0 max(10px, env(safe-area-inset-bottom));
    background: color-mix(in srgb, var(--panel) 92%, transparent);
    backdrop-filter: blur(10px); /* the build adds the prefix */
    border-top: 1px solid var(--line);
    z-index: 3;
  }
  .stepper .btn {
    display: inline-flex;
    align-items: center;
    gap: 4px;
  }
  .pos {
    font-size: 12.5px;
  }
  .toolbar {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 4px 8px;
    position: sticky;
    top: 0;
    padding: 6px 0;
    background: var(--panel);
    z-index: 2;
  }
  .back {
    padding: 0 8px;
    margin-left: -8px;
  }
  .back-label {
    display: none;
  }
  .spacer {
    flex: 1;
  }
  h1 {
    margin: 10px 0 8px;
    font-size: 21px;
    line-height: 1.3;
    letter-spacing: -0.015em;
  }
  .meta {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 6px;
    color: var(--muted);
    font-size: 13px;
    margin-top: 4px;
  }
  .crumbs {
    display: flex;
    gap: 5px;
  }
  .crumbs a:hover:not(:disabled),
  .who:hover:not(:disabled) {
    color: var(--text);
    text-decoration: underline;
  }
  .remote {
    color: var(--notice);
  }
  .back-to-options {
    align-self: flex-start;
    margin-bottom: 6px;
  }
  article :global(.md.body) {
    margin-top: 18px;
    font-size: 14.5px;
  }
  .callout {
    margin-top: 14px;
    padding: 10px 12px;
    border-radius: 10px;
    background: var(--sunken);
    font-size: 13.5px;
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 6px;
  }
  .callout.default {
    background: var(--default-soft);
  }
  .link {
    text-decoration: underline;
  }
  .file {
    margin-top: 14px;
    border: 1px solid var(--line);
    border-radius: 10px;
    overflow: hidden;
  }
  .file summary {
    padding: 8px 12px;
    background: var(--sunken);
    cursor: pointer;
  }
  .file-md {
    padding: 4px 14px;
    max-height: 520px;
    overflow: auto;
  }
  .file pre {
    margin: 0;
    padding: 12px;
    max-height: 420px;
    overflow: auto;
    font: 12.5px/1.5 var(--mono);
    white-space: pre-wrap;
  }
  .thread {
    margin-top: 22px;
  }
  .thread-of {
    font-size: 12.5px;
    margin-bottom: 8px;
  }
  .thread-of a {
    color: var(--text);
    text-decoration: underline;
  }
  .act {
    margin-top: 22px;
    padding-top: 18px;
    border-top: 1px solid var(--line);
  }
  /* The answer box under a question's choices continues their section. */
  .replaced {
    margin: 8px 0;
    font-size: 13px;
  }
  a.chip-link {
    text-decoration: none;
    color: inherit;
  }
  a.chip-link:hover {
    border-color: var(--line-strong);
    color: var(--text);
  }
  .replaced-act {
    display: flex;
    align-items: center;
    gap: 10px;
    flex-wrap: wrap;
    font-size: 13px;
  }
  .act.after-choices {
    margin-top: 12px;
    padding-top: 0;
    border-top: 0;
  }
  /* Docked: see dock in the script. Sticky, so at the end of the page it
     sits where it always does; scrolled up, it waits above the stepper. */
  .msgbox.dock,
  .msgbox:focus-within {
    position: sticky;
    bottom: var(--stepper-h, 0px);
    z-index: 3;
    padding-top: 12px;
    padding-bottom: 6px; /* with padding-top, the same 18px as undocked: docking does not change its height */
    background: var(--panel);
    border-top: 1px solid var(--line);
  }
  .msgbox.dock :global(textarea),
  .msgbox:focus-within :global(textarea) {
    max-height: 30vh;
  }
  /* A phone keeps the docked box short: no heading (the placeholder names
     the agent), no "Sent through" line, and a text box that starts at two
     lines and grows with what you write. */
  @media (max-width: 900px) {
    .msgbox.dock :global(.composer > .label),
    .msgbox:focus-within :global(.composer > .label),
    .msgbox.dock :global(.hint),
    .msgbox:focus-within :global(.hint) {
      display: none;
    }
    .msgbox.dock,
    .msgbox:focus-within {
      padding-top: 8px;
    }
    .msgbox.dock :global(textarea),
    .msgbox:focus-within :global(textarea) {
      field-sizing: content;
      min-height: calc(2lh + 18px);
    }
    /* A draft left docked shows its first two lines until you come back. */
    .msgbox.dock:not(:focus-within) :global(textarea) {
      max-height: calc(2lh + 18px);
    }
  }
  .stepper .msg-open {
    display: none;
  }
  @media (max-width: 900px) {
    .stepper .msg-open {
      display: inline-flex;
    }
    .pos.with-msg {
      display: none;
    }
  }
  .foot {
    display: flex;
    gap: 8px;
    margin: 26px 0 28px;
  }
  .loading-head {
    display: flex;
    flex-direction: column;
    gap: 6px;
    margin-top: 8px;
  }
  .skeleton {
    height: 160px;
    border-radius: var(--radius);
    background: var(--sunken);
  }
  @media (max-width: 900px) {
    .pad {
      padding-left: 16px;
      padding-right: 16px;
    }
    .back-label {
      display: inline;
    }
  }
  .task-note {
    white-space: pre-wrap;
    overflow-wrap: anywhere;
  }
  .subtasks {
    margin-top: 14px;
  }
  .subtasks h2 {
    margin: 0 0 6px;
    font-size: 13px;
    font-weight: 600;
  }
  .subtasks h2 .faint {
    font-weight: 400;
  }
  .subtasks ul {
    display: flex;
    flex-direction: column;
    gap: 5px;
    margin: 0;
    padding: 0;
    list-style: none;
  }
  .subtasks li {
    display: flex;
    align-items: center;
    gap: 8px;
    min-width: 0;
    font-size: 13.5px;
  }
  .subtasks li > .chip,
  .subtasks li > .mono {
    flex: none;
    white-space: nowrap;
  }
  .sub-title {
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    color: inherit;
  }
  .subtasks li.done .sub-title,
  .subtasks li.dropped .sub-title {
    color: var(--muted);
  }
  .subtasks li.dropped .sub-title {
    text-decoration: line-through;
  }
  .box {
    flex: none;
    display: grid;
    place-items: center;
    width: 18px;
    height: 18px;
    padding: 0;
    border-radius: 5px;
    border: 1.5px solid var(--line-strong);
    background: var(--panel);
    color: transparent;
    cursor: pointer;
  }
  .box.on {
    border-color: var(--ok);
    background: var(--ok);
    color: var(--panel);
  }
  .box:disabled {
    cursor: default;
  }
  .box:hover:not(:disabled),
  .box:focus-visible {
    border-color: var(--ok);
    color: var(--ok);
    outline: none;
  }
</style>
