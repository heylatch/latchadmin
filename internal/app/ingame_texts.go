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
// when they're kicked, and on warning cards. {reason}, {until} and {by} are filled in.
var gameTexts = map[string]map[string]string{
	"en": {
		"notWhitelisted": "You're not on this server's whitelist. Your request was sent to the admins.",
		"adminsOnly":     "Only admins can join this server right now.",
		"banned":         "You're banned from this server: {reason}",
		"bannedUntil":    "You're banned from this server until {until}: {reason}",
		"starting":       "The server is starting. Try again in a moment.",
		"checking":       "Checking access",
		"tooFast":        "Too many tries. Wait a minute and connect again.",
		"kicked":         "Kicked: {reason}",
		"warnLabel":      "Warning",
		"warnFrom":       "Warning from {by}",
		"warnAck":        "I understand",
	},
	"tr": {
		"notWhitelisted": "Bu sunucunun izin listesinde değilsin. İsteğin yöneticilere iletildi.",
		"adminsOnly":     "Bu sunucuya şu an sadece yöneticiler girebiliyor.",
		"banned":         "Bu sunucudan yasaklandın: {reason}",
		"bannedUntil":    "{until} tarihine kadar bu sunucudan yasaklandın: {reason}",
		"starting":       "Sunucu açılıyor. Birazdan tekrar dene.",
		"checking":       "Erişim kontrol ediliyor",
		"tooFast":        "Çok fazla deneme yaptın. Bir dakika bekleyip tekrar bağlan.",
		"kicked":         "Sunucudan atıldın: {reason}",
		"warnLabel":      "Uyarı",
		"warnFrom":       "{by} tarafından uyarı",
		"warnAck":        "Anladım",
	},
	"de": {
		"notWhitelisted": "Du stehst nicht auf der Whitelist dieses Servers. Deine Anfrage wurde an die Admins geschickt.",
		"adminsOnly":     "Diesem Server können gerade nur Admins beitreten.",
		"banned":         "Du bist von diesem Server gebannt: {reason}",
		"bannedUntil":    "Du bist bis {until} von diesem Server gebannt: {reason}",
		"starting":       "Der Server startet gerade. Versuch es gleich noch einmal.",
		"checking":       "Zugang wird geprüft",
		"tooFast":        "Zu viele Versuche. Warte eine Minute und verbinde dich dann erneut.",
		"kicked":         "Vom Server geworfen: {reason}",
		"warnLabel":      "Verwarnung",
		"warnFrom":       "Verwarnung von {by}",
		"warnAck":        "Verstanden",
	},
	"es": {
		"notWhitelisted": "No estás en la lista blanca de este servidor. Tu solicitud se ha enviado a los administradores.",
		"adminsOnly":     "Ahora mismo solo los administradores pueden entrar en este servidor.",
		"banned":         "Estás baneado de este servidor: {reason}",
		"bannedUntil":    "Estás baneado de este servidor hasta el {until}: {reason}",
		"starting":       "El servidor se está iniciando. Vuelve a intentarlo en un momento.",
		"checking":       "Comprobando el acceso",
		"tooFast":        "Demasiados intentos. Espera un minuto y vuelve a conectarte.",
		"kicked":         "Has sido expulsado: {reason}",
		"warnLabel":      "Advertencia",
		"warnFrom":       "Advertencia de {by}",
		"warnAck":        "Entendido",
	},
	"fr": {
		"notWhitelisted": "Tu n'es pas sur la liste blanche de ce serveur. Ta demande a été envoyée aux admins.",
		"adminsOnly":     "Seuls les admins peuvent rejoindre ce serveur pour le moment.",
		"banned":         "Tu es banni de ce serveur : {reason}",
		"bannedUntil":    "Tu es banni de ce serveur jusqu'au {until} : {reason}",
		"starting":       "Le serveur démarre. Réessaie dans un instant.",
		"checking":       "Vérification de l'accès",
		"tooFast":        "Trop de tentatives. Attendez une minute avant de vous reconnecter.",
		"kicked":         "Tu as été expulsé : {reason}",
		"warnLabel":      "Avertissement",
		"warnFrom":       "Avertissement de {by}",
		"warnAck":        "J'ai compris",
	},
	"it": {
		"notWhitelisted": "Non sei nella whitelist di questo server. La tua richiesta è stata inviata agli admin.",
		"adminsOnly":     "Al momento solo gli admin possono entrare in questo server.",
		"banned":         "Sei bannato da questo server: {reason}",
		"bannedUntil":    "Sei bannato da questo server fino al {until}: {reason}",
		"starting":       "Il server si sta avviando. Riprova tra un momento.",
		"checking":       "Verifica dell'accesso",
		"tooFast":        "Troppi tentativi. Aspetta un minuto e riconnettiti.",
		"kicked":         "Sei stato espulso: {reason}",
		"warnLabel":      "Avvertimento",
		"warnFrom":       "Avvertimento da {by}",
		"warnAck":        "Ho capito",
	},
	"pt": {
		"notWhitelisted": "Você não está na whitelist deste servidor. Seu pedido foi enviado aos admins.",
		"adminsOnly":     "No momento, só os admins podem entrar neste servidor.",
		"banned":         "Você está banido deste servidor: {reason}",
		"bannedUntil":    "Você está banido deste servidor até {until}: {reason}",
		"starting":       "O servidor está iniciando. Tente de novo em instantes.",
		"checking":       "Verificando o acesso",
		"tooFast":        "Muitas tentativas. Espere um minuto e conecte-se de novo.",
		"kicked":         "Você foi expulso: {reason}",
		"warnLabel":      "Aviso",
		"warnFrom":       "Aviso de {by}",
		"warnAck":        "Entendi",
	},
	"ru": {
		"notWhitelisted": "Вас нет в белом списке этого сервера. Ваш запрос отправлен администраторам.",
		"adminsOnly":     "Сейчас на этот сервер могут зайти только администраторы.",
		"banned":         "Вы забанены на этом сервере: {reason}",
		"bannedUntil":    "Вы забанены на этом сервере до {until}: {reason}",
		"starting":       "Сервер запускается. Попробуйте ещё раз через минуту.",
		"checking":       "Проверка доступа",
		"tooFast":        "Слишком много попыток. Подожди минуту и подключись снова.",
		"kicked":         "Вас выгнали с сервера: {reason}",
		"warnLabel":      "Предупреждение",
		"warnFrom":       "Предупреждение от {by}",
		"warnAck":        "Понятно",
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

// fill replaces {name} placeholders in s.
func fill(s string, vars map[string]string) string {
	for k, v := range vars {
		s = strings.ReplaceAll(s, "{"+k+"}", v)
	}
	return s
}
