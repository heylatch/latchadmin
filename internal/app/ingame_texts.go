package app

import "strings"

// NoticeLangs are the languages the panel's own in-game texts come in.
var NoticeLangs = []string{"en", "tr", "de", "es", "fr", "it", "pt", "ru"}

// ValidNoticeLang reports whether lang is one of NoticeLangs.
func ValidNoticeLang(lang string) bool {
	for _, l := range NoticeLangs {
		if l == lang {
			return true
		}
	}
	return false
}

// gameTexts are the texts the latchadmin resource shows players: on the connecting screen when it turns them away,
// when they're kicked, on warning cards, while they wait in the queue and in chat about their reports. The words in
// braces are filled in.
var gameTexts = map[string]map[string]string{
	"en": {
		"notWhitelisted":    "You're not on this server's whitelist. Your request was sent to the admins.",
		"adminsOnly":        "Only admins can join this server right now.",
		"banned":            "You're banned from this server: {reason}",
		"bannedUntil":       "You're banned from this server until {until}: {reason}",
		"starting":          "The server is starting. Try again in a moment.",
		"checking":          "Checking access",
		"tooFast":           "Too many tries. Wait a minute and connect again.",
		"kicked":            "Kicked: {reason}",
		"warnLabel":         "Warning",
		"warnFrom":          "Warning from {by}",
		"warnAck":           "I understand",
		"queueWait":         "You're {position} of {total} in line. Keep this window open.",
		"queueFull":         "The server and its queue are full. Try again in a few minutes.",
		"reportSent":        "Your report was sent to the admins.",
		"reportClaimed":     "{by} is looking at your report.",
		"reportClosed":      "Your report was closed. Thanks for telling us.",
		"reportTooShort":    "Write a little more, so the admins know what happened.",
		"reportTooMany":     "Too many reports. Wait a few minutes.",
		"reportTooManyOpen": "You already have {count} reports waiting. You can send another when one is closed.",
		"reportFailed":      "Your report couldn't be sent. Try again in a moment.",
		"reportUsage":       "Use /{command} and what happened, for example who and where.",
		"reportAlert":       "New report from {name}",
	},
	"tr": {
		"notWhitelisted":    "Bu sunucunun izin listesinde değilsin. İsteğin yöneticilere iletildi.",
		"adminsOnly":        "Bu sunucuya şu an sadece yöneticiler girebiliyor.",
		"banned":            "Bu sunucudan yasaklandın: {reason}",
		"bannedUntil":       "{until} tarihine kadar bu sunucudan yasaklandın: {reason}",
		"starting":          "Sunucu açılıyor. Birazdan tekrar dene.",
		"checking":          "Erişim kontrol ediliyor",
		"tooFast":           "Çok fazla deneme yaptın. Bir dakika bekleyip tekrar bağlan.",
		"kicked":            "Sunucudan atıldın: {reason}",
		"warnLabel":         "Uyarı",
		"warnFrom":          "{by} tarafından uyarı",
		"warnAck":           "Anladım",
		"queueWait":         "Sıradasın: {position} / {total}. Bu pencereyi kapatma.",
		"queueFull":         "Sunucu ve sırası dolu. Birkaç dakika sonra tekrar dene.",
		"reportSent":        "Raporun yöneticilere iletildi.",
		"reportClaimed":     "{by} raporunla ilgileniyor.",
		"reportClosed":      "Raporun kapatıldı. Haber verdiğin için teşekkürler.",
		"reportTooShort":    "Biraz daha yaz ki yöneticiler ne olduğunu anlasın.",
		"reportTooMany":     "Çok fazla rapor gönderdin. Birkaç dakika bekle.",
		"reportTooManyOpen": "Bekleyen {count} raporun var. Biri kapatılınca yenisini gönderebilirsin.",
		"reportFailed":      "Raporun gönderilemedi. Birazdan tekrar dene.",
		"reportUsage":       "/{command} yazıp ne olduğunu anlat, örneğin kim ve nerede.",
		"reportAlert":       "{name} yeni bir rapor gönderdi",
	},
	"de": {
		"notWhitelisted":    "Du stehst nicht auf der Whitelist dieses Servers. Deine Anfrage wurde an die Admins geschickt.",
		"adminsOnly":        "Diesem Server können gerade nur Admins beitreten.",
		"banned":            "Du bist von diesem Server gebannt: {reason}",
		"bannedUntil":       "Du bist bis {until} von diesem Server gebannt: {reason}",
		"starting":          "Der Server startet gerade. Versuch es gleich noch einmal.",
		"checking":          "Zugang wird geprüft",
		"tooFast":           "Zu viele Versuche. Warte eine Minute und verbinde dich dann erneut.",
		"kicked":            "Vom Server geworfen: {reason}",
		"warnLabel":         "Verwarnung",
		"warnFrom":          "Verwarnung von {by}",
		"warnAck":           "Verstanden",
		"queueWait":         "Du bist {position} von {total} in der Warteschlange. Lass dieses Fenster offen.",
		"queueFull":         "Der Server und die Warteschlange sind voll. Versuch es in ein paar Minuten noch einmal.",
		"reportSent":        "Deine Meldung wurde an die Admins geschickt.",
		"reportClaimed":     "{by} kümmert sich um deine Meldung.",
		"reportClosed":      "Deine Meldung wurde geschlossen. Danke für den Hinweis.",
		"reportTooShort":    "Schreib etwas mehr, damit die Admins wissen, was passiert ist.",
		"reportTooMany":     "Zu viele Meldungen. Warte ein paar Minuten.",
		"reportTooManyOpen": "Du hast bereits {count} offene Meldungen. Du kannst eine weitere schicken, sobald eine geschlossen wurde.",
		"reportFailed":      "Deine Meldung konnte nicht gesendet werden. Versuch es gleich noch einmal.",
		"reportUsage":       "Schreib /{command} und was passiert ist, zum Beispiel wer und wo.",
		"reportAlert":       "Neue Meldung von {name}",
	},
	"es": {
		"notWhitelisted":    "No estás en la lista blanca de este servidor. Tu solicitud se ha enviado a los administradores.",
		"adminsOnly":        "Ahora mismo solo los administradores pueden entrar en este servidor.",
		"banned":            "Estás baneado de este servidor: {reason}",
		"bannedUntil":       "Estás baneado de este servidor hasta el {until}: {reason}",
		"starting":          "El servidor se está iniciando. Vuelve a intentarlo en un momento.",
		"checking":          "Comprobando el acceso",
		"tooFast":           "Demasiados intentos. Espera un minuto y vuelve a conectarte.",
		"kicked":            "Has sido expulsado: {reason}",
		"warnLabel":         "Advertencia",
		"warnFrom":          "Advertencia de {by}",
		"warnAck":           "Entendido",
		"queueWait":         "Eres el {position} de {total} en la cola. Mantén esta ventana abierta.",
		"queueFull":         "El servidor y la cola están llenos. Vuelve a intentarlo en unos minutos.",
		"reportSent":        "Tu reporte se ha enviado a los administradores.",
		"reportClaimed":     "{by} está revisando tu reporte.",
		"reportClosed":      "Tu reporte se ha cerrado. Gracias por avisar.",
		"reportTooShort":    "Escribe un poco más para que los administradores sepan qué ha pasado.",
		"reportTooMany":     "Demasiados reportes. Espera unos minutos.",
		"reportTooManyOpen": "Ya tienes {count} reportes pendientes. Podrás enviar otro cuando se cierre alguno.",
		"reportFailed":      "No se ha podido enviar tu reporte. Vuelve a intentarlo en un momento.",
		"reportUsage":       "Usa /{command} y lo que ha pasado, por ejemplo quién y dónde.",
		"reportAlert":       "Nuevo reporte de {name}",
	},
	"fr": {
		"notWhitelisted":    "Tu n'es pas sur la liste blanche de ce serveur. Ta demande a été envoyée aux admins.",
		"adminsOnly":        "Seuls les admins peuvent rejoindre ce serveur pour le moment.",
		"banned":            "Tu es banni de ce serveur : {reason}",
		"bannedUntil":       "Tu es banni de ce serveur jusqu'au {until} : {reason}",
		"starting":          "Le serveur démarre. Réessaie dans un instant.",
		"checking":          "Vérification de l'accès",
		"tooFast":           "Trop de tentatives. Attendez une minute avant de vous reconnecter.",
		"kicked":            "Tu as été expulsé : {reason}",
		"warnLabel":         "Avertissement",
		"warnFrom":          "Avertissement de {by}",
		"warnAck":           "J'ai compris",
		"queueWait":         "Tu es {position} sur {total} dans la file d'attente. Garde cette fenêtre ouverte.",
		"queueFull":         "Le serveur et sa file d'attente sont pleins. Réessaie dans quelques minutes.",
		"reportSent":        "Ton signalement a été envoyé aux admins.",
		"reportClaimed":     "{by} s'occupe de ton signalement.",
		"reportClosed":      "Ton signalement a été fermé. Merci de nous avoir prévenus.",
		"reportTooShort":    "Écris-en un peu plus pour que les admins sachent ce qui s'est passé.",
		"reportTooMany":     "Trop de signalements. Attends quelques minutes.",
		"reportTooManyOpen": "Tu as déjà {count} signalements en attente. Tu pourras en envoyer un autre quand l'un d'eux sera fermé.",
		"reportFailed":      "Ton signalement n'a pas pu être envoyé. Réessaie dans un instant.",
		"reportUsage":       "Utilise /{command} et ce qui s'est passé, par exemple qui et où.",
		"reportAlert":       "Nouveau signalement de {name}",
	},
	"it": {
		"notWhitelisted":    "Non sei nella whitelist di questo server. La tua richiesta è stata inviata agli admin.",
		"adminsOnly":        "Al momento solo gli admin possono entrare in questo server.",
		"banned":            "Sei bannato da questo server: {reason}",
		"bannedUntil":       "Sei bannato da questo server fino al {until}: {reason}",
		"starting":          "Il server si sta avviando. Riprova tra un momento.",
		"checking":          "Verifica dell'accesso",
		"tooFast":           "Troppi tentativi. Aspetta un minuto e riconnettiti.",
		"kicked":            "Sei stato espulso: {reason}",
		"warnLabel":         "Avvertimento",
		"warnFrom":          "Avvertimento da {by}",
		"warnAck":           "Ho capito",
		"queueWait":         "Sei {position} di {total} in coda. Tieni aperta questa finestra.",
		"queueFull":         "Il server e la coda sono pieni. Riprova tra qualche minuto.",
		"reportSent":        "La tua segnalazione è stata inviata agli admin.",
		"reportClaimed":     "{by} sta esaminando la tua segnalazione.",
		"reportClosed":      "La tua segnalazione è stata chiusa. Grazie per averci avvisato.",
		"reportTooShort":    "Scrivi qualcosa in più, così gli admin capiscono cosa è successo.",
		"reportTooMany":     "Troppe segnalazioni. Aspetta qualche minuto.",
		"reportTooManyOpen": "Hai già {count} segnalazioni in attesa. Potrai inviarne un'altra quando una verrà chiusa.",
		"reportFailed":      "Non è stato possibile inviare la tua segnalazione. Riprova tra un momento.",
		"reportUsage":       "Usa /{command} e cosa è successo, per esempio chi e dove.",
		"reportAlert":       "Nuova segnalazione da {name}",
	},
	"pt": {
		"notWhitelisted":    "Você não está na whitelist deste servidor. Seu pedido foi enviado aos admins.",
		"adminsOnly":        "No momento, só os admins podem entrar neste servidor.",
		"banned":            "Você está banido deste servidor: {reason}",
		"bannedUntil":       "Você está banido deste servidor até {until}: {reason}",
		"starting":          "O servidor está iniciando. Tente de novo em instantes.",
		"checking":          "Verificando o acesso",
		"tooFast":           "Muitas tentativas. Espere um minuto e conecte-se de novo.",
		"kicked":            "Você foi expulso: {reason}",
		"warnLabel":         "Aviso",
		"warnFrom":          "Aviso de {by}",
		"warnAck":           "Entendi",
		"queueWait":         "Você é o {position} de {total} na fila. Mantenha esta janela aberta.",
		"queueFull":         "O servidor e a fila estão cheios. Tente de novo em alguns minutos.",
		"reportSent":        "Sua denúncia foi enviada aos admins.",
		"reportClaimed":     "{by} está cuidando da sua denúncia.",
		"reportClosed":      "Sua denúncia foi encerrada. Obrigado por avisar.",
		"reportTooShort":    "Escreva um pouco mais para os admins saberem o que aconteceu.",
		"reportTooMany":     "Muitas denúncias. Espere alguns minutos.",
		"reportTooManyOpen": "Você já tem {count} denúncias em espera. Você poderá enviar outra quando uma for encerrada.",
		"reportFailed":      "Não foi possível enviar sua denúncia. Tente de novo em instantes.",
		"reportUsage":       "Use /{command} e o que aconteceu, por exemplo quem e onde.",
		"reportAlert":       "Nova denúncia de {name}",
	},
	"ru": {
		"notWhitelisted":    "Вас нет в белом списке этого сервера. Ваш запрос отправлен администраторам.",
		"adminsOnly":        "Сейчас на этот сервер могут зайти только администраторы.",
		"banned":            "Вы забанены на этом сервере: {reason}",
		"bannedUntil":       "Вы забанены на этом сервере до {until}: {reason}",
		"starting":          "Сервер запускается. Попробуйте ещё раз через минуту.",
		"checking":          "Проверка доступа",
		"tooFast":           "Слишком много попыток. Подожди минуту и подключись снова.",
		"kicked":            "Вас выгнали с сервера: {reason}",
		"warnLabel":         "Предупреждение",
		"warnFrom":          "Предупреждение от {by}",
		"warnAck":           "Понятно",
		"queueWait":         "Вы {position} из {total} в очереди. Не закрывайте это окно.",
		"queueFull":         "Сервер и очередь заполнены. Попробуйте ещё раз через несколько минут.",
		"reportSent":        "Ваша жалоба отправлена администраторам.",
		"reportClaimed":     "{by} рассматривает вашу жалобу.",
		"reportClosed":      "Ваша жалоба закрыта. Спасибо, что сообщили.",
		"reportTooShort":    "Напишите чуть подробнее, чтобы администраторы поняли, что случилось.",
		"reportTooMany":     "Слишком много жалоб. Подождите несколько минут.",
		"reportTooManyOpen": "Жалоб в ожидании: {count}. Новую можно отправить, когда одну из них закроют.",
		"reportFailed":      "Не удалось отправить вашу жалобу. Попробуйте ещё раз через минуту.",
		"reportUsage":       "Введите /{command} и что случилось, например кто и где.",
		"reportAlert":       "Новая жалоба от {name}",
	},
}

// textsFor returns the in-game texts in lang, English for an unknown language.
func textsFor(lang string) map[string]string {
	t, ok := gameTexts[lang]
	if !ok {
		t = gameTexts["en"]
	}
	out := make(map[string]string, len(t))
	for k, v := range t {
		out[k] = v
	}
	return out
}

// autoBanTexts are the reasons of automatic bans. Only the panel uses them, so they aren't in the sync.
var autoBanTexts = map[string]string{
	"en": "{count} warnings: {reason}",
	"tr": "{count} uyarı: {reason}",
	"de": "{count} Verwarnungen: {reason}",
	"es": "{count} advertencias: {reason}",
	"fr": "{count} avertissements : {reason}",
	"it": "{count} avvertimenti: {reason}",
	"pt": "{count} avisos: {reason}",
	"ru": "Предупреждения ({count}): {reason}",
}

func autoBanText(lang string) string {
	if t, ok := autoBanTexts[lang]; ok {
		return t
	}
	return autoBanTexts["en"]
}

// fill replaces {name} placeholders in s. What is filled in isn't looked at again, so a reason that contains one
// stays as written.
func fill(s string, vars map[string]string) string {
	pairs := make([]string, 0, 2*len(vars))
	for k, v := range vars {
		pairs = append(pairs, "{"+k+"}", v)
	}
	return strings.NewReplacer(pairs...).Replace(s)
}
