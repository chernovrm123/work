// Русские тексты вместо стандартных подсказок браузера ("Please lengthen this text...").
// Язык этих подсказок зависит от браузера, поэтому подменяем их через setCustomValidity.
(function () {
  function message(el) {
    var v = el.validity;
    if (v.customError) return ""; // своё сообщение (например, у поля даты) не трогаем
    if (el.tagName === "SELECT" && v.valueMissing) return "Выберите вариант из списка";
    if (v.valueMissing) return "Заполните это поле";
    if (v.tooShort) {
      return "Слишком короткое значение: нужно не менее " + el.minLength +
             " символов (сейчас " + el.value.length + ")";
    }
    if (v.tooLong) return "Слишком длинное значение: не более " + el.maxLength + " символов";
    if (v.typeMismatch && el.type === "email") return "Введите корректный email, например name@example.com";
    if (v.badInput) return "Введите корректное значение";
    return "";
  }

  // Событие invalid не всплывает, поэтому слушаем его на стадии перехвата.
  document.addEventListener("invalid", function (e) {
    var el = e.target;
    var msg = message(el);
    if (msg) {
      el.setCustomValidity(msg);
      el.dataset.ruMsg = msg;
    }
  }, true);

  // Когда пользователь меняет значение, снимаем НАШЕ сообщение, чтобы проверка прошла заново.
  function clear(e) {
    var el = e.target;
    if (el.dataset && el.dataset.ruMsg && el.validationMessage === el.dataset.ruMsg) {
      el.setCustomValidity("");
      delete el.dataset.ruMsg;
    }
  }
  document.addEventListener("input", clear);
  document.addEventListener("change", clear);
})();
