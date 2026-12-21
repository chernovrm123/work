// Страница статистики: данные берутся через fetch с JSON-эндпоинтов, графики рисует Chart.js.
(function () {
  var MONTHS = ["Январь", "Февраль", "Март", "Апрель", "Май", "Июнь",
                "Июль", "Август", "Сентябрь", "Октябрь", "Ноябрь", "Декабрь"];
  var COLORS = ["#4a7bd0", "#e8883a", "#58a55c", "#c0504d", "#8c6bb1", "#d4b32c", "#3aa6b9", "#8a8a8a"];
  var money = new Intl.NumberFormat("ru-RU", { style: "currency", currency: "RUB" });

  var catForm = document.getElementById("cat-form");
  var catStatus = document.getElementById("cat-status");
  var catBox = document.getElementById("cat-box");
  var monthStatus = document.getElementById("month-status");
  var monthBox = document.getElementById("month-box");
  var yearSelect = document.getElementById("year-select");

  var catChart = null;
  var monthChart = null;

  function setStatus(el, text, isError) {
    el.textContent = text;
    el.className = isError ? "status error" : "status";
  }

  // Запрашивает JSON. Ошибки сервера приходят как {"error": "..."} — показываем их текст.
  function getJSON(url) {
    return fetch(url, { headers: { "Accept": "application/json" } }).then(function (resp) {
      if (resp.status === 401) {
        window.location.href = "/login"; // сессия закончилась
        throw new Error("Требуется вход в систему");
      }
      return resp.json().catch(function () { return null; }).then(function (data) {
        if (!resp.ok) {
          throw new Error((data && data.error) || "Ошибка сервера (" + resp.status + ")");
        }
        return data;
      });
    });
  }

  if (typeof Chart === "undefined") {
    var msg = "Не удалось загрузить библиотеку графиков Chart.js. Проверьте подключение к интернету.";
    setStatus(catStatus, msg, true);
    setStatus(monthStatus, msg, true);
    return;
  }

  // ---------- круговая диаграмма по категориям ----------

  function loadCategories() {
    var params = new URLSearchParams();
    var fd = new FormData(catForm); // в FormData попадают скрытые поля с датой ГГГГ-ММ-ДД
    ["from", "to"].forEach(function (key) {
      var v = fd.get(key);
      if (v) params.append(key, v);
    });
    var url = "/api/stats/by-category" + (params.toString() ? "?" + params : "");

    setStatus(catStatus, "Загрузка…");
    getJSON(url).then(renderCategories).catch(function (err) {
      setStatus(catStatus, err.message, true);
      catBox.hidden = true;
    });
  }

  function renderCategories(data) {
    if (catChart) { catChart.destroy(); catChart = null; }

    if (data.items.length === 0) {
      catBox.hidden = true;
      setStatus(catStatus, "Нет трат за выбранный период.");
      return;
    }
    setStatus(catStatus, "Итого: " + money.format(data.total));
    catBox.hidden = false; // canvas нужно показать до создания графика, иначе у него нет размера

    catChart = new Chart(document.getElementById("cat-chart"), {
      type: "pie",
      data: {
        labels: data.items.map(function (i) { return i.category; }),
        datasets: [{
          data: data.items.map(function (i) { return i.total; }),
          backgroundColor: data.items.map(function (_, idx) { return COLORS[idx % COLORS.length]; })
        }]
      },
      options: {
        responsive: true,
        maintainAspectRatio: false,
        plugins: {
          legend: { position: "right" },
          tooltip: {
            callbacks: {
              label: function (ctx) {
                var item = data.items[ctx.dataIndex];
                return ctx.label + ": " + money.format(item.total) + " (трат: " + item.count + ")";
              }
            }
          }
        }
      }
    });
  }

  // ---------- столбчатая диаграмма по месяцам ----------

  function loadMonths() {
    setStatus(monthStatus, "Загрузка…");
    getJSON("/api/stats/by-month?year=" + encodeURIComponent(yearSelect.value))
      .then(renderMonths)
      .catch(function (err) {
        setStatus(monthStatus, err.message, true);
        monthBox.hidden = true;
      });
  }

  function renderMonths(data) {
    if (monthChart) { monthChart.destroy(); monthChart = null; }

    if (data.total === 0) {
      monthBox.hidden = true;
      setStatus(monthStatus, "В " + data.year + " году трат нет.");
      return;
    }
    setStatus(monthStatus, "Итого за " + data.year + " год: " + money.format(data.total));
    monthBox.hidden = false;

    monthChart = new Chart(document.getElementById("month-chart"), {
      type: "bar",
      data: {
        labels: MONTHS,
        datasets: [{
          label: "Траты",
          data: data.months.map(function (m) { return m.total; }),
          backgroundColor: COLORS[0]
        }]
      },
      options: {
        responsive: true,
        maintainAspectRatio: false,
        scales: { y: { beginAtZero: true } },
        plugins: {
          legend: { display: false },
          tooltip: {
            callbacks: {
              label: function (ctx) {
                var m = data.months[ctx.dataIndex];
                return money.format(m.total) + " (трат: " + m.count + ")";
              }
            }
          }
        }
      }
    });
  }

  // ---------- события ----------

  catForm.addEventListener("submit", function (e) {
    e.preventDefault(); // страница не перезагружается: данные придут через fetch
    loadCategories();
  });
  document.getElementById("cat-reset").addEventListener("click", function () {
    catForm.querySelectorAll("input").forEach(function (input) {
      input.value = "";
      // Событие input заставляет поле даты сбросить своё сообщение об ошибке.
      input.dispatchEvent(new Event("input", { bubbles: true }));
    });
    loadCategories();
  });
  yearSelect.addEventListener("change", loadMonths);

  loadCategories();
  loadMonths();
})();
