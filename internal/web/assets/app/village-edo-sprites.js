/* Illustrated Old Japan (Edo / Sengoku) building sprite catalog.
   All 9 modular RGBA WebP sprites live under /assets/sprites/edo/*.webp and match
   the exact isometric pixel-art craft of the Forest Herbarium PNG pack. */

export const EDO_BUILDING_META = {
  posthouse: { name: 'Hikyaku Tea House', namePl: 'Herbaciarnia Kurierska', sprite: '/assets/sprites/edo/posthouse.webp' },
  guildboard: { name: 'Kōsatsu Board', namePl: 'Tablica Kōsatsu', sprite: '/assets/sprites/edo/guildboard.webp' },
  watchtower: { name: 'Yagura Pagoda', namePl: 'Pagoda Yagura', sprite: '/assets/sprites/edo/watchtower.webp' },
  windmill: { name: 'Zen Pavilion', namePl: 'Pawilon Architekta', sprite: '/assets/sprites/edo/windmill.webp' },
  forge: { name: 'Katana Forge', namePl: 'Kuźnia Katan (Kajiya)', sprite: '/assets/sprites/edo/forge.webp' },
  gate: { name: 'Torii Gatehouse', namePl: 'Brama Torii', sprite: '/assets/sprites/edo/gate.webp' },
  oak: { name: 'Sakura Shrine', namePl: 'Święta Sakura', sprite: '/assets/sprites/edo/oak.webp' },
  garrison: { name: 'Tenshu Keep', namePl: 'Zamek Tenshu', sprite: '/assets/sprites/edo/garrison.webp' },
  library: { name: 'Scroll Pavilion', namePl: 'Pawilon Zwojów', sprite: '/assets/sprites/edo/library.webp' },
};

export function getEdoBuildingSpriteUrl(type) {
  const key = String(type || 'library').toLowerCase();
  return EDO_BUILDING_META[key]?.sprite || EDO_BUILDING_META.library.sprite;
}
