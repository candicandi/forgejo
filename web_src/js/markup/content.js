import {renderMermaid} from './mermaid.js';
import {renderMath} from './math.js';
import {renderCodeCopy} from './codecopy.ts';
import {renderAsciicast} from './asciicast.js';
import {renderExternal} from './external.js';
import {initMarkupTasklist} from './tasklist.js';
import {renderSuggestions} from './suggestion.js';

// code that runs for all markup content, either in the whole document or only in
// the given container (e.g. content that was dynamically inserted into the page)
/** @param {ParentNode} [container] */
export function initMarkupContent(container = document) {
  renderMermaid(container);
  renderMath(container);
  renderCodeCopy(container);
  renderAsciicast(container);
  if (container === document) renderExternal();
}

// code that only runs for comments
/** @param {ParentNode} [container] */
export function initCommentContent(container = document) {
  initMarkupTasklist(container);
  renderSuggestions(container);
}
