"use strict";

(function () {
  var peersEl = document.getElementById("peers");
  var errorEl = document.getElementById("error");

  function showError(msg) {
    errorEl.textContent = msg;
    errorEl.hidden = false;
  }

  function renderPeers(data) {
    peersEl.textContent = "";
    if (!data || !data.peers) {
      peersEl.textContent = "No peer data available.";
      return;
    }
    data.peers.forEach(function (p) {
      var card = document.createElement("div");
      card.className = "peer-card";

      var nameEl = document.createElement("div");
      nameEl.className = "name";
      nameEl.textContent = p.peer || p.name || p.address || "unknown";
      card.appendChild(nameEl);

      var stateEl = document.createElement("div");
      var state = p.state || "unknown";
      stateEl.className = "state " + state;
      stateEl.textContent = state + " — AS " + (p["remote-as"] || "?");
      card.appendChild(stateEl);

      peersEl.appendChild(card);
    });
  }

  if (window.McpHost) {
    window.McpHost.callTool("ze_execute", { command: "show bgp" })
      .then(function (result) {
        var answer = result.content[0].text;
        if (result.isError) {
          throw new Error(answer);
        }
        renderPeers(JSON.parse(answer));
      })
      .catch(function (err) { showError("Tool call failed: " + err.message); });
  } else {
    peersEl.textContent = "Waiting for MCP host connection.";
  }
})();
