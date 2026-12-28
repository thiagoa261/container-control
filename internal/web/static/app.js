"use strict";

const dialog = document.getElementById("dialog");
const notice = document.getElementById("notice");

// Regiões que chegaram novas enquanto um menu estava aberto.
const waiting = new Set();

function openMenus() {
	return document.querySelectorAll("details.menu[open]");
}

function closeMenus(except) {
	for (const menu of openMenus()) {
		if (menu !== except) {
			menu.open = false;
		}
	}
}

// A borda interna do diálogo também tem o próprio diálogo como alvo, então vale a posição.
function clickedOutside(event) {
	if (event.target !== dialog || keepsOpen()) {
		return false;
	}

	const box = dialog.getBoundingClientRect();

	return event.clientX < box.left || event.clientX > box.right || event.clientY < box.top || event.clientY > box.bottom;
}

function keepsOpen() {
	return dialog.querySelector("[data-keep-open]") !== null;
}

dialog.addEventListener("cancel", (event) => {
	if (keepsOpen()) {
		event.preventDefault();
	}
});

document.addEventListener("click", (event) => {
	closeMenus(event.target.closest("details.menu"));

	if (event.target.closest(".menu-item")) {
		closeMenus();
	}

	if (event.target.closest("[data-close]") || clickedOutside(event)) {
		dialog.close();
	}

	const copyButton = event.target.closest("[data-copy]");

	if (copyButton) {
		copy(copyButton);
	}

	if (event.target.closest("[data-dismiss]")) {
		notice.replaceChildren();
	}
});

async function copy(button) {
	const source = document.getElementById(button.dataset.copy);

	try {
		await navigator.clipboard.writeText(source.textContent);
		button.textContent = "Copiado";
	} catch {
		// Sem HTTPS o navegador não deixa copiar; o texto fica selecionado para o Ctrl+C.
		getSelection().selectAllChildren(source);
		button.textContent = "Aperte Ctrl+C";
	}
}

document.addEventListener("keydown", (event) => {
	if (event.key !== "Escape") {
		return;
	}

	for (const menu of openMenus()) {
		menu.open = false;
		menu.querySelector("summary").focus();
	}
});

document.addEventListener(
	"toggle",
	() => {
		if (openMenus().length > 0) {
			return;
		}

		for (const region of waiting) {
			htmx.trigger(region, "refresh");
		}

		waiting.clear();
	},
	true,
);

document.addEventListener("htmx:beforeRequest", (event) => {
	if (event.detail.requestConfig.verb !== "get") {
		notice.replaceChildren();
	}

	// A linha mostra o andamento, então o diálogo não precisa esperar a resposta.
	if (event.target.matches("[data-close-on-submit]")) {
		dialog.close();
	}
});

document.addEventListener("htmx:afterRequest", (event) => {
	// 204 é "salvo": o formulário só continua aberto quando volta com erros.
	if (event.detail.xhr.status === 204 && event.target.closest("#dialog")) {
		dialog.close();
	}
});

document.addEventListener("htmx:beforeSwap", (event) => {
	const region = event.detail.target;

	// Trocar a lista agora fecharia o menu na mão de quem está usando.
	if (region.querySelector("details.menu[open]")) {
		event.detail.shouldSwap = false;
		waiting.add(region);
	}
});

document.addEventListener("htmx:afterSwap", (event) => {
	if (event.detail.target === dialog && !dialog.open) {
		dialog.showModal();
	}
});

const logs = document.getElementById("logs");

if (logs) {
	followLogs(logs);
}

function followLogs(box) {
	const maxLines = 2000;
	const status = document.getElementById("logs-status");

	let source = null;
	let queue = [];

	function connect() {
		source = new EventSource(box.dataset.logs);

		// Cada conexão manda as últimas linhas de novo, então a tela recomeça do zero.
		source.addEventListener("open", () => {
			queue = [];
			box.replaceChildren();
			status.textContent = "Ao vivo";
		});

		source.addEventListener("message", (event) => {
			if (queue.length === 0) {
				requestAnimationFrame(show);
			}

			queue.push(event.data);
		});

		source.addEventListener("end", () => {
			disconnect("O container está parado");
		});

		source.addEventListener("error", () => {
			if (source?.readyState === EventSource.CLOSED) {
				disconnect("Não foi possível ler os logs");
			} else {
				status.textContent = "Reconectando…";
			}
		});
	}

	function disconnect(message) {
		source?.close();
		source = null;
		status.textContent = message;
	}

	function show() {
		// Só acompanha as linhas novas se a pessoa já estava no fim.
		const atEnd = box.scrollHeight - box.scrollTop - box.clientHeight < 40;

		box.insertAdjacentHTML("beforeend", queue.join(""));
		queue = [];

		while (box.childElementCount > maxLines) {
			box.firstElementChild.remove();
		}

		if (atEnd) {
			box.scrollTop = box.scrollHeight;
		}
	}

	document.addEventListener("htmx:afterSwap", (event) => {
		const state = event.detail.target.querySelector("#detail-content")?.dataset.state;

		if (state === "running" && !source) {
			connect();
		}
	});

	connect();
}
