<script setup lang="ts">
import { computed } from 'vue'

const props = withDefaults(defineProps<{ name: string; size?: number; fill?: boolean }>(), {
  size: 16,
  fill: false,
})

const paths: Record<string, string> = {
  play: 'M8 5v14l11-7z',
  plus: 'M12 5v14M5 12h14',
  folder: 'M3.5 7.5a2 2 0 0 1 2-2h4l2 2h7a2 2 0 0 1 2 2v8a2 2 0 0 1-2 2h-13a2 2 0 0 1-2-2z',
  settings: 'M4 7h10M18 7h2M4 17h2M10 17h10M14 4v6M6 14v6',
  terminal: 'M3.5 5h17v14h-17zM7 9l3 3-3 3M12.5 15H17',
  box: 'm12 3 8 4.5v9L12 21l-8-4.5v-9zM4 7.5l8 4.5 8-4.5M12 12v9',
  sun: 'M12 7a5 5 0 1 0 0 10 5 5 0 0 0 0-10M12 2v2M12 20v2M2 12h2M20 12h2M5.2 5.2l1.4 1.4M17.4 17.4l1.4 1.4M18.8 5.2l-1.4 1.4M6.6 17.4l-1.4 1.4',
  moon: 'M20 14.5A8 8 0 0 1 9.5 4a8.2 8.2 0 1 0 10.5 10.5z',
  cpu: 'M7 7h10v10H7zM9.5 3v4M14.5 3v4M9.5 17v4M14.5 17v4M3 9.5h4M3 14.5h4M17 9.5h4M17 14.5h4',
  disk: 'M4.5 6c0-1.7 3.4-3 7.5-3s7.5 1.3 7.5 3-3.4 3-7.5 3-7.5-1.3-7.5-3zM4.5 6v12c0 1.7 3.4 3 7.5 3s7.5-1.3 7.5-3V6M4.5 12c0 1.7 3.4 3 7.5 3s7.5-1.3 7.5-3',
  shield: 'M12 3.5 19 6v5.5c0 4.4-3 7.3-7 9-4-1.7-7-4.6-7-9V6zM9 12l2 2 4-4',
  backup: 'M4 12a8 8 0 1 0 2.3-5.6M4 5v4h4M12 8v4l2.5 1.5',
  user: 'M12 11a3.5 3.5 0 1 0 0-7 3.5 3.5 0 0 0 0 7M5 20a7 7 0 0 1 14 0',
  search: 'M10.5 4a6.5 6.5 0 1 0 0 13 6.5 6.5 0 0 0 0-13M15.5 15.5l4 4',
  check: 'm5 12.5 4.2 4.2L19 7',
  warning: 'M12 3.8 21 20H3zM12 9v5M12 17.2v.1',
  clock: 'M12 3.5a8.5 8.5 0 1 0 0 17 8.5 8.5 0 0 0 0-17M12 7.5V12l3 2',
  download: 'M12 4v10M7.5 9.5 12 14l4.5-4.5M5 19h14',
  close: 'M6 6l12 12M18 6 6 18',
  stop: 'M6 6h12v12H6z',
  trash: 'M4 7h16M9 7V5h6v2M6.5 7l.8 12h9.4l.8-12M10 11v5M14 11v5',
}

const d = computed(() => paths[props.name] || paths.box)
</script>

<template>
  <svg :width="size" :height="size" viewBox="0 0 24 24" class="icon" :class="{ fill }" aria-hidden="true">
    <path :d="d" />
  </svg>
</template>
