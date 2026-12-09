import {expect, test} from 'vitest';
import {initCompWebHookEditor} from './WebHookEditor.js';

const appriseRow = (value) => `<div class="ui fluid action input apprise-url">
  <input name="apprise_url" value="${value}">
  <button class="ui small icon button apprise-remove-url" type="button"></button>
</div>`;

function renderAppriseForm(...values) {
  document.body.innerHTML = `<div class="new webhook"><form>
    <div id="apprise-urls">${values.map(appriseRow).join('')}</div>
    <button type="button" id="apprise-add-url"></button>
  </form></div>`;
  initCompWebHookEditor();
}

const urlInputs = () => Array.from(document.querySelectorAll('#apprise-urls input'));
const removeButtons = () => Array.from(document.querySelectorAll('.apprise-remove-url'));
const addButton = () => document.querySelector('#apprise-add-url');

test('apprise urls keep one row that cannot be removed', () => {
  renderAppriseForm('');

  expect(urlInputs()).toHaveLength(1);
  expect(removeButtons()[0].disabled).toBe(true);
  expect(addButton().disabled).toBe(true);
});

test('apprise url can be added once the last row is filled in', () => {
  renderAppriseForm('');

  const input = urlInputs()[0];
  input.value = 'json://localhost';
  input.dispatchEvent(new Event('input', {bubbles: true}));
  expect(addButton().disabled).toBe(false);

  addButton().click();
  expect(urlInputs().map((i) => i.value)).toEqual(['json://localhost', '']);
  expect(urlInputs()[1].getAttribute('name')).toBe('apprise_url');
  expect(document.activeElement).toBe(urlInputs()[1]);
  expect(removeButtons().map((b) => b.disabled)).toEqual([false, false]);
  expect(addButton().disabled).toBe(true);
});

test('apprise url rows can be removed', () => {
  renderAppriseForm('json://one', 'json://two', 'json://three');

  expect(removeButtons().map((b) => b.disabled)).toEqual([false, false, false]);
  expect(addButton().disabled).toBe(false);

  removeButtons()[1].click();
  expect(urlInputs().map((i) => i.value)).toEqual(['json://one', 'json://three']);

  removeButtons()[0].click();
  expect(urlInputs().map((i) => i.value)).toEqual(['json://three']);
  expect(removeButtons()[0].disabled).toBe(true);
});

test('apprise url rows ignore forms without them', () => {
  document.body.innerHTML = '<div class="new webhook"><form></form></div>';

  expect(() => initCompWebHookEditor()).not.toThrow();
});
