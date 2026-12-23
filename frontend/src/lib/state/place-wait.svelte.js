// How long the place the page is trying may take (the API's limit, in
// seconds), while a request that tries it is on the way; 0 otherwise. The
// blocking overlay of that request shows its time against the limit. A runes
// module: read by the overlay's component.

export const placeWait = $state({ seconds: 0 });

export function startPlaceWait(seconds) {
  placeWait.seconds = seconds > 0 ? seconds : 0;
}

export function endPlaceWait() {
  placeWait.seconds = 0;
}
