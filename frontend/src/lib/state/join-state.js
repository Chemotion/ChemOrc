// joinState makes one object of the parts of a page's state, with their getters
// and setters as they are (a spread would read each value once).
export function joinState(...parts) {
  const joined = {};
  for (const part of parts) Object.defineProperties(joined, Object.getOwnPropertyDescriptors(part));
  return joined;
}
