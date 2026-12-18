<script setup>
import { data } from './loc.data.ts'
import LocChart from './LocChart.vue'
</script>

# Lines of code over time

<LocChart :snapshots="data" />
