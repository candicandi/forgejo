// Copyright 2026 The Forgejo Authors. All rights reserved.
// SPDX-License-Identifier: GPL-3.0-or-later

// Keeps the issue and pull request page up to date: when the issue changes on the
// server (new comments, labels, state changes, reactions...), the changed parts of the
// page are fetched and morphed into the page, without disturbing what the user is doing.
//
// Changes are signalled by "issue-updated" events of the user event stream; when that
// stream is unavailable, the issue version is polled instead.

import $ from 'jquery';
import {Idiomorph} from 'idiomorph/dist/idiomorph.esm.js';
import {GET} from '../modules/fetch.ts';
import {subscribeUserEvent} from '../modules/user-events.ts';
import {initCompReactionSelector} from './comp/ReactionSelector.js';
import {initCommentContent, initMarkupContent} from '../markup/content.js';
import {initRepoIssueContentHistory} from './repo-issue-content.js';
import {initRepoPullRequestUpdate} from './repo-issue.js';
import {initRepoPullRequestMergeForm} from './repo-issue-pr-form.js';

// ids of the elements that are updated from the server
export const regionIds = ['issue-title-region', 'issue-timeline', 'issue-sidebar'];

// elements of the regions that are never touched by a refresh, as they hold user input
const preservedSelector = '#issue-comment-form-item';

// attributes that are changed client-side and are not to be reverted to their server value
const clientStateAttributes = new Set(['open', 'tabindex', 'role', 'title']);

// the last server-rendered HTML of markup elements that were replaced by a refresh
const serverMarkup = new WeakMap<Element, string>();

// isMarkupChanged returns whether the rendered markdown of newNode differs from the one
// of oldNode, which might have been modified client-side
export function isMarkupChanged(oldNode: Element, newNode: Element): boolean {
  const known = serverMarkup.get(oldNode);
  if (known !== undefined) return known !== newNode.innerHTML;
  // the raw content is next to the rendered one, it is not touched client-side
  const oldRaw = oldNode.parentElement?.querySelector(':scope > .raw-content');
  const newRaw = newNode.parentElement?.querySelector(':scope > .raw-content');
  if (oldRaw && newRaw) return oldRaw.textContent !== newRaw.textContent;
  return oldNode.textContent.trim() !== newNode.textContent.trim();
}

const debounceMs = 1000;
const retryMs = 2000;

// isRefreshBlocked returns why the page can't be refreshed right now, or '' if it can
export function isRefreshBlocked(doc: Document = document): string {
  if (doc.visibilityState !== 'visible') return 'hidden';
  // dropdowns and modals would be closed by the refresh
  if (doc.querySelector('[aria-expanded=true], .dialog-dropdown dialog:popover-open, .ui.dropdown.active, .ui.modal.active')) return 'menu';
  // the user is editing the issue title, the issue or a comment
  if (doc.querySelector('#issue-title-editor:not(.tw-hidden), .edit-content-zone:not(.tw-hidden)')) return 'editing';
  // the user is writing a reply to a code comment
  if (doc.querySelector('.comment-code-cloud .comment-form:not(.tw-hidden)')) return 'editing';
  // the user is merging the pull request
  if (doc.querySelector('#pull-request-merge-form form')) return 'merging';
  // the user is typing somewhere in the updated regions
  const active = doc.activeElement;
  if (active?.matches('input, textarea, select, [contenteditable]') && !active.closest(preservedSelector) &&
      regionIds.some((id) => doc.getElementById(id)?.contains(active))) return 'editing';
  return '';
}

function initAddedContent(el: Element) {
  const $el = $(el);
  // see initGlobalCommon: "custom" dropdowns are managed by their own code
  $el.find('.ui.dropdown:not(.custom)').addBack('.ui.dropdown:not(.custom)').dropdown();
  initCompReactionSelector($el);
}

class IssueAutoRefresher {
  container: HTMLElement;
  issueId: string;
  refreshUrl: string;
  versionUrl: string;
  version: string;
  refreshing = false;
  pending = false;
  debounceTimer: ReturnType<typeof setTimeout> | null = null;
  retryTimer: ReturnType<typeof setTimeout> | null = null;

  constructor(container: HTMLElement) {
    this.container = container;
    this.issueId = container.getAttribute('data-issue-id');
    this.refreshUrl = container.getAttribute('data-autorefresh-url');
    this.versionUrl = container.getAttribute('data-autorefresh-version-url');
    this.version = container.getAttribute('data-autorefresh-version');
  }

  start() {
    const subscribed = subscribeUserEvent('issue-updated', (data) => this.onIssueUpdated(data), {
      onUnavailable: () => this.startPolling(),
    });
    if (subscribed) {
      // catch up with changes missed while the connection was down
      subscribeUserEvent('open', () => this.checkVersion());
    } else {
      this.startPolling();
    }
    // catch up with changes missed while the page was hidden (e.g. the computer slept)
    document.addEventListener('visibilitychange', () => {
      if (document.visibilityState === 'visible') this.checkVersion();
    });
    // the e2e tests use this event to trigger a check without waiting
    document.addEventListener('simulate-polling-interval', () => this.checkVersion());
  }

  startPolling() {
    const {MinTimeout} = window.config.notificationSettings;
    if (!MinTimeout || MinTimeout <= 0) return;
    setInterval(() => {
      if (document.visibilityState === 'visible') this.checkVersion();
    }, MinTimeout);
  }

  onIssueUpdated(data: string) {
    let issueId: string;
    try {
      issueId = String(JSON.parse(data).issue_id);
    } catch (error) {
      console.error('invalid issue-updated event', data, error);
      return;
    }
    if (issueId !== this.issueId) return;
    // one change usually results in several events
    clearTimeout(this.debounceTimer);
    this.debounceTimer = setTimeout(() => this.checkVersion(), debounceMs);
  }

  async checkVersion() {
    if (this.refreshing) return;
    try {
      const resp = await GET(this.versionUrl);
      if (!resp.ok) return;
      const {version} = await resp.json();
      if (version !== this.version) this.requestRefresh();
    } catch (error) {
      console.error('failed to check the issue version', error);
    }
  }

  requestRefresh() {
    this.pending = true;
    this.tryRefresh();
  }

  tryRefresh() {
    clearTimeout(this.retryTimer);
    if (!this.pending || this.refreshing) return;
    if (isRefreshBlocked()) {
      // try again later, when the user is done
      this.retryTimer = setTimeout(() => this.tryRefresh(), retryMs);
      return;
    }
    this.pending = false;
    this.refresh();
  }

  async refresh() {
    this.refreshing = true;
    try {
      const resp = await GET(this.refreshUrl);
      if (!resp.ok) return;
      const doc = new DOMParser().parseFromString(await resp.text(), 'text/html');
      // the user might have started doing something while the request was running
      if (isRefreshBlocked()) {
        this.pending = true;
        return;
      }
      this.apply(doc);
    } catch (error) {
      console.error('failed to refresh the issue', error);
    } finally {
      this.refreshing = false;
      if (this.pending) this.tryRefresh();
    }
  }

  apply(doc: Document) {
    const newContainer = doc.querySelector<HTMLElement>('.issue-content');
    const newVersion = newContainer?.getAttribute('data-autorefresh-version');
    if (!newVersion) return;

    // Idiomorph moves the new elements out of doc, so look up everything needed beforehand
    const newStatusButton = doc.getElementById('status-button');
    const newRegions = new Map(regionIds.map((id) => [id, doc.getElementById(id)]));

    const added: Element[] = [];
    // rendered markdown is modified client-side (code copy buttons, mermaid...), so it is
    // only replaced when the source changed, and then post-processed again
    const markupChanged: Element[] = [];
    let newMergeBox: Element | null = null;

    for (const id of regionIds) {
      const oldEl = document.getElementById(id);
      const newEl = newRegions.get(id);
      if (!oldEl || !newEl) continue;

      Idiomorph.morph(oldEl, newEl, {
        morphStyle: 'outerHTML',
        ignoreActiveValue: true,
        callbacks: {
          beforeNodeMorphed(oldNode: Node, newNode: Node) {
            if (!(oldNode instanceof Element) || !(newNode instanceof Element)) return true;
            if (oldNode.matches(preservedSelector)) return false;
            if (oldNode.id === 'pull-merge-box') {
              // contains a Vue app; replaced as a whole after morphing
              newMergeBox = newNode;
              return false;
            }
            if (oldNode.matches('.render-content.markup')) {
              if (isMarkupChanged(oldNode, newNode)) {
                oldNode.innerHTML = newNode.innerHTML;
                serverMarkup.set(oldNode, newNode.innerHTML);
                markupChanged.push(oldNode);
              }
              // its attributes still have to be updated (e.g. data-can-edit)
              for (const {name, value} of newNode.attributes) oldNode.setAttribute(name, value);
              return false;
            }
            // the "edited" menu added by initRepoIssueContentHistory
            if (oldNode.matches('.content-history-menu')) return false;
            return true;
          },
          beforeNodeRemoved(node: Node) {
            if (!(node instanceof Element)) return true;
            return !node.matches(`${preservedSelector}, .content-history-menu`);
          },
          afterNodeAdded(node: Node) {
            if (node instanceof Element) added.push(node);
          },
          beforeAttributeUpdated(attr: string, _node: Element, updateType: string) {
            if (clientStateAttributes.has(attr)) return false;
            if (updateType === 'remove' && attr.startsWith('aria-')) return false;
            return true;
          },
        },
      });
    }

    this.updateStatusButton(newStatusButton);
    if (newMergeBox) this.replaceMergeBox(newMergeBox);

    for (const el of added) {
      if (!el.isConnected) continue;
      initAddedContent(el);
    }
    for (const el of [...added, ...markupChanged]) {
      if (!el.isConnected) continue;
      // the markup functions look for ".markup" elements inside of the container
      const container = el.matches('.markup') ? el.parentElement : el;
      initMarkupContent(container);
      initCommentContent(container);
    }
    // updates the "edited" menus, it removes the existing ones itself
    initRepoIssueContentHistory();

    this.version = newVersion;
  }

  // the close/reopen button is in the preserved comment form, but follows the state of the issue
  updateStatusButton(newButton: HTMLElement | null) {
    const oldButton = document.getElementById('status-button');
    if (!oldButton || !newButton) return;
    for (const attr of ['value', 'data-status', 'data-status-and-comment']) {
      oldButton.setAttribute(attr, newButton.getAttribute(attr));
    }
    const hasComment = Boolean(document.querySelector<HTMLTextAreaElement>('#comment-form textarea')?.value.trim());
    const label = newButton.getAttribute(hasComment ? 'data-status-and-comment' : 'data-status');
    oldButton.innerHTML = newButton.innerHTML;
    oldButton.querySelector('span').textContent = label;
  }

  replaceMergeBox(newMergeBox: Element) {
    const oldMergeBox = document.getElementById('pull-merge-box');
    if (!oldMergeBox) return;
    const mergeBox = document.importNode(newMergeBox, true);
    // scripts inserted by DOMParser are not executed, recreate them
    for (const oldScript of mergeBox.querySelectorAll('script')) {
      const script = document.createElement('script');
      for (const {name, value} of oldScript.attributes) script.setAttribute(name, value);
      script.textContent = oldScript.textContent;
      oldScript.replaceWith(script);
    }
    oldMergeBox.replaceWith(mergeBox);
    initAddedContent(mergeBox);
    initMarkupContent(mergeBox);
    initRepoPullRequestUpdate();
    initRepoPullRequestMergeForm();
  }
}

export function initRepoIssueAutoRefresh() {
  const container = document.querySelector<HTMLElement>('.repository.view.issue .issue-content[data-autorefresh-version-url]');
  if (!container) return;
  new IssueAutoRefresher(container).start();
}
