<script>
  import AddressField from "./AddressField.svelte";
  import { ADDRESS_PREFIX } from "../util/address-check.js";
  let value = $state(ADDRESS_PREFIX);
  let valid = $state(false);
</script>

<label for="harness-address">Web address</label>
<AddressField id="harness-address" bind:value bind:valid />
<span data-testid="valid">{valid ? "yes" : "no"}</span>
