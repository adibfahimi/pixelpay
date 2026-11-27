const $ = (id) => document.getElementById(id);

let state = null;
let settingsLoaded = false;
let currentError = "";
let pollTimer = null;
let pendingSend = null;

function bindingsReady() {
  return Boolean(window.go && window.go.main && window.go.main.App);
}

function whenReady(callback) {
  if (bindingsReady()) {
    callback();
    return;
  }

  setTimeout(() => whenReady(callback), 50);
}

async function invoke(method, ...args) {
  if (!bindingsReady()) {
    throw new Error("Application bridge is not ready.");
  }

  try {
    return await window.go.main.App[method](...args);
  } catch (error) {
    throw new Error(errorMessage(error));
  }
}

function errorMessage(error) {
  if (!error) return "Unknown error";
  if (typeof error === "string") return error;
  if (error.message) return error.message;
  return String(error);
}

function toast(message) {
  const element = $("toast");
  element.textContent = message;
  element.classList.remove("hidden");

  window.clearTimeout(toast.timer);
  toast.timer = window.setTimeout(() => element.classList.add("hidden"), 4200);
}

function showError(error) {
  const message = errorMessage(error);
  toast(message);
  return message;
}

function formatAmount(value) {
  return Number(value || 0).toLocaleString("en-US");
}

function shorten(value, head = 10, tail = 6) {
  if (!value) return "—";
  if (value.length <= head + tail + 3) return value;
  return `${value.slice(0, head)}…${value.slice(-tail)}`;
}

function formatTime(nanoseconds) {
  const date = new Date(Number(nanoseconds) / 1e6);
  if (Number.isNaN(date.getTime())) return "—";
  return date.toLocaleString();
}

function renderHistory(result) {
  const body = $("history-body");
  const empty = $("history-empty");
  const total = $("history-total");

  body.innerHTML = "";
  empty.classList.toggle("hidden", result.transactions.length > 0);
  total.textContent = result.total
    ? `${result.total} transaction(s)`
    : "";

  for (const tx of result.transactions) {
    const row = document.createElement("tr");

    const typeCell = document.createElement("td");
    const type = document.createElement("span");
    type.className = `type-badge ${tx.direction}`;
    type.textContent = tx.direction;
    typeCell.appendChild(type);
    row.appendChild(typeCell);

    const amountCell = document.createElement("td");
    amountCell.textContent = `${formatAmount(tx.amount)} PXL`;
    row.appendChild(amountCell);

    const feeCell = document.createElement("td");
    feeCell.textContent = tx.fee ? `${formatAmount(tx.fee)} PXL` : "—";
    row.appendChild(feeCell);

    const counterpartyCell = document.createElement("td");
    const counterparty = document.createElement("span");
    counterparty.className = "counterparty";
    if (tx.direction === "mined") {
      counterparty.textContent = "Mining reward";
    } else if (tx.direction === "self") {
      counterparty.textContent = "Self";
    } else {
      counterparty.textContent = shorten(tx.counterparty, 12, 8);
      counterparty.title = tx.counterparty;
    }
    counterpartyCell.appendChild(counterparty);
    row.appendChild(counterpartyCell);

    const statusCell = document.createElement("td");
    const status = document.createElement("span");
    status.className = `status-text ${tx.pending ? "pending" : ""}`;
    status.textContent = tx.pending
      ? "Pending"
      : `Confirmed · #${tx.blockHeight}`;
    statusCell.appendChild(status);
    row.appendChild(statusCell);

    const timeCell = document.createElement("td");
    timeCell.textContent = formatTime(tx.timestamp);
    row.appendChild(timeCell);

    const hashCell = document.createElement("td");
    const hash = document.createElement("button");
    hash.type = "button";
    hash.className = "hash-button";
    hash.textContent = shorten(tx.hash, 10, 6);
    hash.title = tx.hash;
    hash.addEventListener("click", () => {
      $("tx-hash").value = tx.hash;
      checkStatus();
    });
    hashCell.appendChild(hash);
    row.appendChild(hashCell);

    body.appendChild(row);
  }
}

async function loadHistory() {
  if (!state || !state.unlocked) return;

  try {
    const result = await invoke("History", 50, 0);
    renderHistory(result);
  } catch (error) {
    $("history-total").textContent = "History unavailable";
  }
}

function render() {
  if (!state) return;

  const online = Boolean(state.connected);
  const badge = $("node-badge");
  badge.textContent = online ? "online" : "offline";
  badge.className = `badge ${online ? "badge-online" : "badge-offline"}`;

  $("network-dot").classList.toggle("online", online);
  $("connection-detail").textContent = online
    ? "Account synced"
    : state.error || "Node unavailable";

  if (state.error && state.error !== currentError) {
    currentError = state.error;
    toast(state.error);
  }
  if (!state.error) currentError = "";

  const unlocked = Boolean(state.unlocked);
  $("lock-view").classList.toggle("hidden", unlocked);
  $("wallet-view").classList.toggle("hidden", !unlocked);
  $("lock-btn").classList.toggle("hidden", !unlocked);

  $("data-dir").textContent = state.dataDir ? `Data: ${state.dataDir}` : "";

  const hasWallet = Boolean(state.hasWallet);
  $("create-view").classList.toggle("hidden", unlocked || hasWallet);
  $("unlock-view").classList.toggle("hidden", unlocked || !hasWallet);

  if (hasWallet) {
    $("unlock-copy").textContent = state.encrypted
      ? "This wallet is encrypted. Enter the passphrase you chose when you created it."
      : "This wallet is not encrypted. Leave the passphrase blank to unlock it.";
  }

  updateCreateWarning();

  if (!unlocked) {
    $("history-body").innerHTML = "";
    $("history-empty").classList.add("hidden");
    $("history-total").textContent = "";
    return;
  }

  $("balance").textContent = formatAmount(state.balance);
  $("available").textContent = formatAmount(state.available);
  $("pending").textContent = formatAmount(state.pending);
  $("address").textContent = state.address || "—";
  $("node-address").textContent = state.nodeAddress || "—";
  $("wallet-path").textContent = state.walletPath
    ? `Wallet file: ${state.walletPath}`
    : "";

  if (!settingsLoaded) {
    $("node-input").value = state.nodeAddress || "";
    $("tls-ca").value = state.tlsCA || "";
    $("tls-server-name").value = state.tlsServerName || "";
    $("token").placeholder = state.tokenSet
      ? "Saved token — leave blank to keep"
      : "Optional bearer token";
    settingsLoaded = true;
  }
}

async function refresh() {
  if (!bindingsReady()) return;

  try {
    const next = await invoke("GetState");
    if (next) {
      state = next;
      render();
    }
  } catch (error) {
    showError(error);
  }
}

function updateCreateWarning() {
  const warning = $("create-warning");
  if (!warning) return;

  warning.classList.toggle("hidden", $("create-passphrase").value.length > 0);
}

async function createWallet() {
  const passphrase = $("create-passphrase").value;
  const confirmation = $("create-confirm").value;
  $("create-error").textContent = "";

  if (passphrase !== confirmation) {
    $("create-error").textContent = "Passphrases do not match.";
    return;
  }

  try {
    const next = await invoke("CreateWallet", passphrase);
    state = next;
    $("create-passphrase").value = "";
    $("create-confirm").value = "";
    settingsLoaded = false;
    render();
    await loadHistory();
    toast("Wallet created");
  } catch (error) {
    $("create-error").textContent = showError(error);
  }
}

async function unlockWallet() {
  const passphrase = $("unlock-passphrase").value;
  $("unlock-error").textContent = "";

  try {
    const next = await invoke("Unlock", passphrase);
    state = next;
    $("unlock-passphrase").value = "";
    settingsLoaded = false;
    render();
    await loadHistory();
    toast("Wallet unlocked");
  } catch (error) {
    $("unlock-error").textContent = showError(error);
  }
}

async function importWallet() {
  const passphrase = $("create-passphrase").value;
  $("create-error").textContent = "";

  try {
    const next = await invoke("ImportWallet", passphrase);
    state = next;
    $("create-passphrase").value = "";
    $("create-confirm").value = "";
    settingsLoaded = false;
    render();
    await loadHistory();
    toast("Wallet imported");
  } catch (error) {
    $("create-error").textContent = showError(error);
  }
}

function sendTransaction() {
  const receiver = $("receiver").value.trim();
  const amount = Number.parseInt($("amount").value, 10);
  const fee = Number.parseInt($("fee").value, 10);

  if (!receiver) {
    toast("Enter a recipient address.");
    return;
  }
  if (!Number.isFinite(amount) || amount <= 0) {
    toast("Amount must be greater than zero.");
    return;
  }
  if (!Number.isFinite(fee) || fee < 1) {
    toast("Fee must be at least 1 PXL.");
    return;
  }

  pendingSend = { receiver, amount, fee };
  $("send-summary").textContent =
    `Send ${formatAmount(amount)} PXL to ${receiver} with a ${formatAmount(fee)} PXL fee. ` +
    "Transactions cannot be reversed after confirmation.";
  $("send-confirm").classList.remove("hidden");
  $("send-result").textContent = "";
  toast("Review the confirmation below, then click Confirm send.");
}

function cancelSend() {
  pendingSend = null;
  $("send-confirm").classList.add("hidden");
  $("send-result").textContent = "";
  toast("Send cancelled");
}

async function confirmSend() {
  if (!pendingSend) return;

  const { receiver, amount, fee } = pendingSend;

  $("send-btn").disabled = true;
  $("send-confirm-btn").disabled = true;
  $("send-result").textContent = "Signing and submitting…";

  try {
    const hash = await invoke("Send", receiver, amount, fee);
    $("send-result").textContent = `Submitted to the mempool: ${hash}`;
    $("tx-hash").value = hash;
    $("receiver").value = "";
    $("amount").value = "";
    toast("Transaction submitted");
    await refresh();
    await loadHistory();
  } catch (error) {
    $("send-result").textContent = showError(error);
  } finally {
    pendingSend = null;
    $("send-confirm").classList.add("hidden");
    $("send-btn").disabled = false;
    $("send-confirm-btn").disabled = false;
  }
}

async function checkStatus() {
  const hash = $("tx-hash").value.trim();
  const pill = $("status-pill");

  if (!hash) {
    toast("Enter a transaction hash.");
    return;
  }

  try {
    const result = await invoke("Status", hash);
    pill.textContent = result;
    pill.className = `status-pill ${result.replace(/\s+/g, "")}`;
    pill.classList.remove("hidden");
  } catch (error) {
    pill.classList.add("hidden");
    showError(error);
  }
}

async function saveSettings() {
  const nodeAddress = $("node-input").value.trim();
  const tlsCA = $("tls-ca").value.trim();
  const tlsServerName = $("tls-server-name").value.trim();
  const token = $("token").value;
  const clearToken = $("clear-token").checked;

  if (!nodeAddress) {
    toast("Node address is required.");
    return;
  }

  $("save-settings").disabled = true;

  try {
    const next = await invoke(
      "SaveSettings",
      nodeAddress,
      token,
      tlsCA,
      tlsServerName,
      clearToken,
    );
    state = next;
    $("token").value = "";
    $("clear-token").checked = false;
    $("settings-result").textContent = "";
    settingsLoaded = false;
    render();
    toast("Settings saved");
  } catch (error) {
    $("settings-result").textContent = showError(error);
  } finally {
    $("save-settings").disabled = false;
  }
}

async function exportWallet() {
  try {
    const path = await invoke("ExportWallet");
    if (path) {
      toast(`Wallet exported to ${path}`);
    }
  } catch (error) {
    showError(error);
  }
}

async function copyAddress() {
  try {
    await invoke("CopyAddress");
    toast("Address copied");
  } catch (error) {
    showError(error);
  }
}

async function lockWallet() {
  try {
    state = await invoke("Lock");
    settingsLoaded = false;
    render();
    toast("Wallet locked");
  } catch (error) {
    showError(error);
  }
}

function bind() {
  $("create-btn").addEventListener("click", createWallet);
  $("create-import-btn").addEventListener("click", importWallet);
  $("unlock-btn").addEventListener("click", unlockWallet);
  $("send-btn").addEventListener("click", sendTransaction);
  $("send-confirm-btn").addEventListener("click", confirmSend);
  $("send-cancel-btn").addEventListener("click", cancelSend);
  $("status-btn").addEventListener("click", checkStatus);
  $("save-settings").addEventListener("click", saveSettings);
  $("export-btn").addEventListener("click", exportWallet);
  $("copy-btn").addEventListener("click", copyAddress);
  $("lock-btn").addEventListener("click", lockWallet);
  $("history-refresh").addEventListener("click", loadHistory);

  $("create-passphrase").addEventListener("input", updateCreateWarning);
  $("create-passphrase").addEventListener("keydown", (event) => {
    if (event.key === "Enter") createWallet();
  });
  $("create-confirm").addEventListener("keydown", (event) => {
    if (event.key === "Enter") createWallet();
  });
  $("unlock-passphrase").addEventListener("keydown", (event) => {
    if (event.key === "Enter") unlockWallet();
  });
  $("tx-hash").addEventListener("keydown", (event) => {
    if (event.key === "Enter") checkStatus();
  });

  for (const id of ["node-input", "tls-ca", "tls-server-name", "token"]) {
    $(id).addEventListener("input", () => {
      settingsLoaded = true;
    });
  }

  $("clear-token").addEventListener("change", () => {
    settingsLoaded = true;
  });
}

whenReady(async () => {
  bind();
  await refresh();
  await loadHistory();
  pollTimer = window.setInterval(refresh, 3000);
  window.setInterval(loadHistory, 10000);
});
