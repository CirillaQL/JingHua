// The language of the page. Its messages are in locales/*.json, from which
// `mygo generate` writes src/locales.ts, and the functions Go calls.
import { locale } from "mygo-runtime";
import { messages } from "./locales";

/**
 * translate says the messages of the page's own HTML, in the language of the
 * moment: data-t is the key of an element's text, data-t-title of its title
 * and data-t-label of its aria-label.
 */
export function translate() {
  document.documentElement.lang = locale();
  const say = (attribute: string, set: (e: HTMLElement, text: string) => void) => {
    for (const e of document.querySelectorAll<HTMLElement>(`[${attribute}]`)) {
      // tests/i18n.test.ts checks that the keys are there and take nothing.
      const key = e.getAttribute(attribute) as "files";
      set(e, messages[key]());
    }
  };
  say("data-t", (e, text) => (e.textContent = text));
  say("data-t-title", (e, text) => (e.title = text));
  say("data-t-label", (e, text) => (e.ariaLabel = text));
}
