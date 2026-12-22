/* Pure helpers for the Add City place field (INK-24); no imports so node --test covers them. */

const name = (place, lang) => place.name?.[lang] ?? place.name?.en ?? place.id;

/** Text shown for a map place in the Add City list: the localized name, then the id the server stores. */
export function placeOptionValue(place, lang) {
  return `${name(place, lang)} \u00b7 ${place.id}`;
}

/** Resolves what the owner typed or picked to a place id of the map; '' when it matches nothing. */
export function resolvePlaceId(raw, places, lang) {
  const text = String(raw ?? '').trim().toLowerCase();
  if (!text) return '';
  const hit = places.find((p) => p.id === text
    || placeOptionValue(p, lang).toLowerCase() === text
    || name(p, lang).toLowerCase() === text);
  return hit ? hit.id : '';
}
