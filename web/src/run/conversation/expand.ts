// Whether the transcript shows every output whole: Transcript sets it for the
// blocks under it, which read it instead of taking it through every item.
import { createContext } from "svelte";

const [getWhole, setWhole, hasWhole] = createContext<() => boolean>();

/** Makes the blocks under the caller show their whole text while whole() holds. */
export function provideWholeOutput(whole: () => boolean) {
  setWhole(whole);
}

/** Whether the caller's block shows its whole text; never outside a transcript. */
export function wholeOutput(): () => boolean {
  return hasWhole() ? getWhole() : () => false;
}
