// Ввод даты цифрами в формате ДД.ММ.ГГГГ вместо <input type="date">.
// Видимое поле показывает ДД.ММ.ГГГГ, а на сервер уходит скрытое поле ГГГГ-ММ-ДД.
// Если JS отключён, остаётся обычное поле type="date".
(function () {
  function pad(n) { return (n < 10 ? "0" : "") + n; }
  function toISO(d) { return d.getFullYear() + "-" + pad(d.getMonth() + 1) + "-" + pad(d.getDate()); }
  function toRu(d) { return pad(d.getDate()) + "." + pad(d.getMonth() + 1) + "." + d.getFullYear(); }

  function check(y, mo, d) {
    var dt = new Date(y, mo - 1, d);
    return dt.getFullYear() === y && dt.getMonth() === mo - 1 && dt.getDate() === d ? dt : null;
  }
  function fromISO(s) {
    var m = /^(\d{4})-(\d{2})-(\d{2})$/.exec(s || "");
    return m ? check(+m[1], +m[2], +m[3]) : null;
  }
  function fromRu(s) {
    var m = /^(\d{2})\.(\d{2})\.(\d{4})$/.exec((s || "").trim());
    return m ? check(+m[3], +m[2], +m[1]) : null;
  }

  function enhance(native) {
    var hidden = document.createElement("input");
    hidden.type = "hidden";
    hidden.name = native.name;

    var text = document.createElement("input");
    text.type = "text";
    text.placeholder = "ДД.ММ.ГГГГ";
    text.autocomplete = "off";
    text.inputMode = "numeric";
    text.maxLength = 10;
    text.required = native.required;
    text.style.maxWidth = "9.5em";

    var initial = fromISO(native.value);
    if (initial) { hidden.value = toISO(initial); text.value = toRu(initial); }

    function sync() {
      var v = text.value.trim();
      if (v === "") { hidden.value = ""; text.setCustomValidity(""); return; }
      var d = fromRu(v);
      if (d) { hidden.value = toISO(d); text.setCustomValidity(""); }
      else { hidden.value = ""; text.setCustomValidity("Введите существующую дату в формате ДД.ММ.ГГГГ"); }
    }

    text.addEventListener("input", function () {
      // Оставляем только цифры и сами расставляем точки: 16122026 -> 16.12.2026
      var digits = text.value.replace(/\D/g, "").slice(0, 8);
      var s = digits;
      if (digits.length > 4) s = digits.slice(0, 2) + "." + digits.slice(2, 4) + "." + digits.slice(4);
      else if (digits.length > 2) s = digits.slice(0, 2) + "." + digits.slice(2);
      text.value = s;
      sync();
    });
    text.addEventListener("blur", sync);

    native.replaceWith(text);
    text.after(hidden);
    sync();
  }

  document.addEventListener("DOMContentLoaded", function () {
    document.querySelectorAll('input[type="date"]').forEach(enhance);
  });
})();
