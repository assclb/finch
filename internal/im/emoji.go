package im

import "strings"

// Use the system emoji font. The wire key stays separate for reaction writes.
var glyphs = map[string]string{
	"OK": "👌", "THUMBSUP": "👍", "THANKS": "🙏", "MUSCLE": "💪", "FINGERHEART": "🫰", "APPLAUSE": "👏", "FISTBUMP": "👊", "JIAYI": "➕1", "DONE": "✅",
	"SMILE": "🙂", "BLUSH": "😁", "LAUGH": "😄", "SMIRK": "😏", "LOL": "😂", "FACEPALM": "🤦", "LOVE": "😍", "WINK": "😉", "PROUD": "😎", "WITTY": "🤓", "SMART": "💡", "SCOWL": "😠", "THINKING": "🤔", "SOB": "😭", "CRY": "😢",
	"ERROR": "❌", "NOSEPICK": "🙄", "HAUGHTY": "😤", "SLAP": "🫣", "SPITBLOOD": "🤮", "TOASTED": "🫠", "GLANCE": "🐺", "BLACKFACE": "🌚", "DULL": "😐", "INNOCENTSMILE": "😇", "JOYFUL": "😆", "WOW": "😮", "TRICK": "😜", "YEAH": "✌️", "ENOUGH": "✋", "TEARS": "🥹", "EMBARRASSED": "😅",
	"KISS": "😘", "SMOOCH": "😚", "DROOL": "🤤", "OBSESSED": "🤩", "MONEY": "🤑", "TEASE": "😝", "SHOWOFF": "😎", "COMFORT": "🫂", "CLAP": "👏", "PRAISE": "🙌", "STRIVE": "💪", "XBLUSH": "😊", "SILENT": "🤐", "WAVE": "👋", "WHAT": "❓", "FROWN": "☹️",
	"SHY": "🫣", "DIZZY": "😵", "LOOKDOWN": "😒", "CHUCKLE": "🤭", "WAIL": "😭", "CRAZY": "🤪", "WHIMPER": "🥺", "HUG": "🤗", "BLUBBER": "😭", "WRONGED": "🥺", "HUSKY": "🐺", "DOGE": "🐶", "SHHH": "🤫", "SMUG": "😏", "ANGRY": "😡", "HAMMER": "🔨", "SHOCKED": "😱",
	"TERROR": "😨", "PETRIFIED": "😳", "SKULL": "💀", "SWEAT": "😓", "SPEECHLESS": "😶", "SLEEP": "😴", "DROWSY": "😪", "YAWN": "🥱", "SICK": "🤒", "PUKE": "🤮", "HEADSET": "🎧", "EATINGFOOD": "😋", "MEMEME": "🙋", "SIGH": "😮‍💨", "TYPING": "⌨️",
	"LEMON": "🍋", "GET": "🆗", "LGTM": "👍", "ONIT": "🫡", "ONESECOND": "☝️", "VRHEADSET": "🥽", "YOUARETHEBEST": "🏆", "SALUTE": "🫡", "SHAKE": "🤝", "HIGHFIVE": "🙌", "UPPERLEFT": "↖️", "THUMBSDOWN": "👎", "TONGUE": "😛", "EYESCLOSED": "😌",
	"CALF": "🐮", "BEAR": "🐻", "BULL": "🐂", "RAINBOWPUKE": "🌈", "ROSE": "🌹", "HEART": "❤️", "PARTY": "🎉", "LIPS": "💋", "BEER": "🍺", "CAKE": "🎂", "GIFT": "🎁", "CUCUMBER": "🥒", "DRUMSTICK": "🍗", "PEPPER": "🌶️", "BUBBLETEA": "🧋",
	"COFFEE": "☕️", "YES": "✅", "NO": "❌", "CHECKMARK": "✔️", "CROSSMARK": "❌", "MINUSONE": "➖1", "HUNDRED": "💯", "PIN": "📌", "ALARM": "⏰", "LOUDSPEAKER": "📢", "TROPHY": "🏆", "FIRE": "🔥", "BOMB": "💣", "MUSIC": "🎵",
	"XMASTREE": "🎄", "SNOWMAN": "⛄", "XMASHAT": "🎅", "FIREWORKS": "🎆", "REDPACKET": "🧧", "FORTUNE": "🧧", "LUCK": "🍀", "FIRECRACKER": "🧨", "HEARTBROKEN": "💔", "POOP": "💩", "SOCCER": "⚽", "BASKETBALL": "🏀", "MOONRABBIT": "🐰", "MOONCAKE": "🥮",
	"FULLMOONFACE": "🌝", "NEWMOONFACE": "🌚", "MOONFACE": "🌚", "MOON": "🌙", "PARTYING": "🥳", "BEAMINGFACE": "😁", "DELIGHTED": "😃", "COLDSWEAT": "😰", "THANKSFACE": "🥹", "SALUTEFACE": "🫡", "SHRUG": "🤷", "CLOWNFACE": "🤡", "HAPPYDRAGON": "🐲",
	"EATING": "🍉", "SLIGHT": "🙄", "DULLSTARE": "👀", "CLEAVER": "🔪", "CANDIEDHAWS": "🍡", "DONNOTGO": "🥹", "ATTENTION": "👀", "WELLDONE": "👍", "FOLLOWME": "🤝", "DETERGENT": "🧼", "AWESOME": "👍", "GOODJOB": "👍", "THANKSHOLDINGBOARD": "🙏", "OKR": "🎯",
	"ROARFORYOU": "🐯", "STICKYRICEBALLS": "🍡", "GOGOGO": "🏃", "TV": "📺", "MOVIE": "🎬", "PUMPKIN": "🎃", "JUBILANTRABBIT": "🐰", "WAVINGHAND": "👋", "OKHAND": "👌", "AWESOMEN": "🐂", "BETRAYED": "💔", "AINAILEDIT": "🤖", "BIGKISS": "💋", "2026": "🎉",
}

// reactionToIMCode matches Official Feishu's reactionCodeToIMCodeMap verbatim.
// Keys present here use these exact wire strings in rich-text Emotion nodes;
// newer emojis not in this map use their exact case-sensitive sprite key.
var reactionToIMCode = map[string]string{
	"18X":           "Lark_Emoji_18x_0",
	"2021":          "2021",
	"ANGRY":         "Lark_Emoji_Angry_0",
	"APPLAUSE":      "Lark_Emoji_Applaud_0",
	"ATTENTION":     "Lark_Emoji_Attention_0",
	"AWESOME":       "Lark_Emoji_Awesome_0",
	"AWESOMEN":      "Awesomen",
	"BEAR":          "Lark_Emoji_Bear_0",
	"BEER":          "Lark_Emoji_Beer_0",
	"BETRAYED":      "Lark_Emoji_Betrayed_0",
	"BIGKISS":       "Lark_Emoji_BigKiss_0",
	"BLACKFACE":     "Lark_Emoji_BlackFace_0",
	"BLUBBER":       "Lark_Emoji_Blubber_0",
	"BLUSH":         "Lark_Emoji_Grin_0",
	"BOMB":          "Lark_Emoji_Bomb_0",
	"BULL":          "Bull",
	"CAKE":          "Lark_Emoji_Cake_0",
	"CALF":          "Calf",
	"CANDIEDHAWS":   "Candiedhaws",
	"CHUCKLE":       "Lark_Emoji_Chuckle_0",
	"CLAP":          "Lark_Emoji_Clap_0",
	"CLEAVER":       "Lark_Emoji_Cleaver_0",
	"COMFORT":       "Lark_Emoji_Comfort_0",
	"CRAZY":         "Lark_Emoji_Crazy_0",
	"CRY":           "Lark_Emoji_Cry_0",
	"CUCUMBER":      "Lark_Emoji_Cucumber_0",
	"DETERGENT":     "Lark_Emoji_Detergent_0",
	"DIZZY":         "Lark_Emoji_Dizzy_0",
	"DONE":          "Done",
	"DONNOTGO":      "Lark_Emoji_DonnotGo_0",
	"DROOL":         "Lark_Emoji_Drool_0",
	"DROWSY":        "Lark_Emoji_Drowsy_0",
	"DULL":          "Lark_Emoji_Dull_0",
	"DULLSTARE":     "Lark_Emoji_DullStare_0",
	"EATING":        "Lark_Emoji_Eating_0",
	"EMBARRASSED":   "Lark_Emoji_Embarrassed_0",
	"ENOUGH":        "Lark_Emoji_Enough_0",
	"ERROR":         "Lark_Emoji_Errr_0",
	"EYESCLOSED":    "Lark_Emoji_EyesClosed_0",
	"FACEPALM":      "Lark_Emoji_Facepalm_0",
	"FINGERHEART":   "Lark_Emoji_FingerHeart_0",
	"FIRECRACKER":   "Firecracker",
	"FIREWORKS":     "Fireworks",
	"FISTBUMP":      "Lark_Emoji_FistBump_0",
	"FOLLOWME":      "Lark_Emoji_FollowMe_0",
	"FORTUNE":       "Fortune",
	"FROWN":         "Lark_Emoji_Frown_0",
	"GIFT":          "Lark_Emoji_Gift_0",
	"GLANCE":        "Lark_Emoji_Glance_0",
	"GOODJOB":       "Lark_Emoji_GoodJob_0",
	"HAMMER":        "Lark_Emoji_Hammer_0",
	"HAUGHTY":       "Lark_Emoji_haughty_0",
	"HEADSET":       "Lark_Emoji_Headset_0",
	"HEART":         "Lark_Emoji_Heart_0",
	"HEARTBROKEN":   "Lark_Emoji_HeartBroken_0",
	"HIGHFIVE":      "Lark_Emoji_HighFive_0",
	"HUG":           "Lark_Emoji_Hug_0",
	"HUSKY":         "Lark_Emoji_Husky_0",
	"INNOCENTSMILE": "Lark_Emoji_InnocentSmile_0",
	"JOYFUL":        "Lark_Emoji_Joyful_0",
	"KISS":          "Lark_Emoji_Kiss_0",
	"LAUGH":         "Lark_Emoji_Laugh_0",
	"LIPS":          "Lark_Emoji_Lips_0",
	"LOL":           "Lark_Emoji_Lol_0",
	"LOOKDOWN":      "Lark_Emoji_LookDown_0",
	"LOVE":          "Lark_Emoji_Love_0",
	"LUCK":          "Luck",
	"MONEY":         "Lark_Emoji_Money_0",
	"MUSCLE":        "Lark_Emoji_Fighting_0",
	"NOSEPICK":      "Lark_Emoji_NosePick_0",
	"OBSESSED":      "Lark_Emoji_Obsessed_0",
	"OK":            "Lark_Emoji_OK_0",
	"PARTY":         "Lark_Emoji_Party_0",
	"PETRIFIED":     "Lark_Emoji_Petrified_0",
	"POOP":          "Lark_Emoji_Poop_0",
	"PRAISE":        "Lark_Emoji_Praise_0",
	"PROUD":         "Lark_Emoji_Proud_0",
	"PUKE":          "Lark_Emoji_Puke_0",
	"RAINBOWPUKE":   "Lark_Emoji_RainbowPuke_0",
	"REDPACKET":     "Redpacket",
	"ROSE":          "Lark_Emoji_Rose_0",
	"SALUTE":        "Salute",
	"SCOWL":         "Lark_Emoji_Scowl_0",
	"SHAKE":         "Lark_Emoji_Shake_0",
	"SHHH":          "Lark_Emoji_Shhh_0",
	"SHOCKED":       "Lark_Emoji_Shocked_0",
	"SHOWOFF":       "Lark_Emoji_ShowOff_0",
	"SHY":           "Lark_Emoji_Shy_0",
	"SICK":          "Lark_Emoji_Sick_0",
	"SILENT":        "Lark_Emoji_Silent_0",
	"SKULL":         "Lark_Emoji_Skull_0",
	"SLAP":          "Lark_Emoji_Slap_0",
	"SLEEP":         "Lark_Emoji_Sleep_0",
	"SLIGHT":        "Lark_Emoji_Slight_0",
	"SMART":         "Lark_Emoji_Smart_0",
	"SMILE":         "Lark_Emoji_Smile_0",
	"SMIRK":         "Lark_Emoji_Smirk_0",
	"SMOOCH":        "Lark_Emoji_Smooch_0",
	"SMUG":          "Lark_Emoji_Smug_0",
	"SOB":           "Lark_Emoji_Sob_0",
	"SPEECHLESS":    "Lark_Emoji_Speechless_0",
	"SPITBLOOD":     "Lark_Emoji_SpitBlood_0",
	"STRIVE":        "Lark_Emoji_Strive_0",
	"SWEAT":         "Lark_Emoji_Sweat_0",
	"TEARS":         "Lark_Emoji_Tears_0",
	"TEASE":         "Lark_Emoji_Tease_0",
	"TERROR":        "Lark_Emoji_Terror_0",
	"THANKS":        "Lark_Emoji_Thanks_0",
	"THINKING":      "Lark_Emoji_Thinking_0",
	"THUMBSUP":      "Lark_Emoji_Thumbsup_0",
	"TOASTED":       "Lark_Emoji_Toasted_0",
	"TONGUE":        "Lark_Emoji_Tongue_0",
	"TRICK":         "Lark_Emoji_Trick_0",
	"UPPERLEFT":     "Lark_Emoji_UpperLeft_0",
	"WAIL":          "Lark_Emoji_Wail_0",
	"WAVE":          "Lark_Emoji_Wave_0",
	"WELLDONE":      "Lark_Emoji_WellDone_0",
	"WHAT":          "Lark_Emoji_What_0",
	"WHIMPER":       "Lark_Emoji_Whimper_0",
	"WINK":          "Lark_Emoji_Wink_0",
	"WITTY":         "Lark_Emoji_Witty_0",
	"WOW":           "Lark_Emoji_Wow_0",
	"WRONGED":       "Lark_Emoji_Wronged_0",
	"XBLUSH":        "Lark_Emoji_Blush_0",
	"YAWN":          "Lark_Emoji_Yawn_0",
	"YEAH":          "Lark_Emoji_Yeah_0",
}

// canonicalMixedCase holds exact case-sensitive wire keys for newer Feishu emojis
// that are not in reactionToIMCode (so case-folded inputs still normalize safely).
var canonicalMixedCase = map[string]string{
	"EATINGFOOD":         "EatingFood",
	"TYPING":             "Typing",
	"LEMON":              "Lemon",
	"THANKSHOLDINGBOARD": "ThanksHoldingBoard",
	"THUMBSDOWN":         "ThumbsDown",
	"DRUMSTICK":          "Drumstick",
	"PEPPER":             "Pepper",
	"BUBBLETEA":          "BubbleTea",
	"COFFEE":             "Coffee",
	"YES":                "Yes",
	"NO":                 "No",
	"CHECKMARK":          "CheckMark",
	"CROSSMARK":          "CrossMark",
	"MINUSONE":           "MinusOne",
	"HUNDRED":            "Hundred",
	"PIN":                "Pin",
	"ALARM":              "Alarm",
	"LOUDSPEAKER":        "Loudspeaker",
	"TROPHY":             "Trophy",
	"FIRE":               "Fire",
	"MUSIC":              "Music",
	"SOCCER":             "Soccer",
	"BASKETBALL":         "Basketball",
	"ROARFORYOU":         "RoarForYou",
	"STICKYRICEBALLS":    "StickyRiceBalls",
	"MEMEME":             "MeMeMe",
	"YOUARETHEBEST":      "YouAreTheBest",
	"XMASTREE":           "XmasTree",
	"SNOWMAN":            "Snowman",
	"XMASHAT":            "XmasHat",
	"ONIT":               "OnIt",
	"ONESECOND":          "OneSecond",
	"SIGH":               "Sigh",
	"PARTYING":           "Partying",
	"GOGOGO":             "GoGoGo",
	"MOVIE":              "Movie",
	"PUMPKIN":            "Pumpkin",
	"MOONCAKE":           "Mooncake",
	"MOONRABBIT":         "MoonRabbit",
	"VRHEADSET":          "VRHeadset",
	"JUBILANTRABBIT":     "JubilantRabbit",
	"HAPPYDRAGON":        "HappyDragon",
	"FULLMOONFACE":       "FullMoonFace",
	"COLDSWEAT":          "ColdSweat",
	"DELIGHTED":          "Delighted",
	"BEAMINGFACE":        "BeamingFace",
	"THANKSFACE":         "ThanksFace",
	"SALUTEFACE":         "SaluteFace",
	"SHRUG":              "Shrug",
	"CLOWNFACE":          "ClownFace",
	"WAVINGHAND":         "WavingHand",
	"SISIASYOUWISH":      "SiSiASYouWish",
	"BEATTHEFOREFRONT":   "BeAtTheForefront",
	"OKHAND":             "OKHand",
	"PURSUEULTIMATE":     "PursueUltimate",
	"CUSTOMERSUCCESS":    "CustomerSuccess",
	"RESPONSIBLE":        "Responsible",
	"AMBITIOUS":          "Ambitious",
	"GET":                "Get",
	"AINAILEDIT":         "AINailedIt",
}

func EmojiName(key string) string {
	// Rich text can use Lark_Emoji_Glance_0 while a reaction uses GLANCE.
	if v, ok := strings.CutPrefix(key, "Lark_Emoji_"); ok {
		key = v
		if base, skin, ok := strings.Cut(v, "_"); ok && len(skin) == 1 && skin[0] >= '0' && skin[0] <= '9' {
			key = base
		}
	}
	// Legacy rich-text names that differ from the reaction/sprite keys.
	switch key {
	case "Applaud":
		return "APPLAUSE"
	case "Fighting":
		return "MUSCLE"
	case "Grin":
		return "BLUSH"
	case "Blush":
		return "XBLUSH"
	case "Errr":
		return "ERROR"
	}
	return key
}

// EmojiWireKey returns the exact case-sensitive key Official Feishu expects inside
// rich-text Emotion nodes (matching reactionCodeToIMCodeMap[k] ?? k).
func EmojiWireKey(key string) string {
	canon := strings.ToUpper(EmojiName(key))
	if wire, ok := reactionToIMCode[canon]; ok {
		return wire
	}
	if exact, ok := canonicalMixedCase[canon]; ok {
		return exact
	}
	return EmojiName(key)
}

func Emoji(key string) string {
	key = EmojiName(key)
	if g := glyphs[strings.ToUpper(key)]; g != "" {
		return g
	}
	if key == "" || len(key) > 64 || strings.ContainsAny(key, "\n\r\t") {
		return "[表情]"
	}
	return "[" + key + "]"
}
