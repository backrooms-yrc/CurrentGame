extends Control

var client: CurrentGameClient
var _is_ready: bool = false

@onready var base_url_edit: LineEdit = $VBox/ServerRow/BaseUrl
@onready var game_id_edit: LineEdit = $VBox/ServerRow/GameId
@onready var app_secret_edit: LineEdit = $VBox/ServerRow/AppSecret
@onready var user_edit: LineEdit = $VBox/AuthRow/Username
@onready var pass_edit: LineEdit = $VBox/AuthRow/Password
@onready var room_name_edit: LineEdit = $VBox/RoomRow/RoomName
@onready var room_id_edit: LineEdit = $VBox/RoomRow/RoomId
@onready var relay_edit: LineEdit = $VBox/ActionRow/RelayMsg
@onready var log_view: RichTextLabel = $VBox/Log

func _ready() -> void:
	client = CurrentGameClient.new()
	client.logged_in.connect(func(s): _log("Logged in UID: %s" % s.get("uid", "")))
	client.auth_error.connect(func(c, m): _log("Auth error %d: %s" % [c, m]))
	client.config_loaded.connect(func(cfg): _log("Config loaded default=%s" % cfg.get("provider_default", "")))
	client.provider_switched.connect(func(t, n): _log("Provider switched: %s (%d)" % [n, t]))
	client.connected.connect(func(p): _log("MP Connected: %s" % p))
	client.disconnected.connect(func(r): _log("MP Disconnected: %s" % r))
	client.room_list_received.connect(func(rooms): _log("Rooms (%d): %s" % [rooms.size(), str(rooms)]))
	client.room_joined.connect(func(r):
		room_id_edit.text = str(r.get("room_id", ""))
		_log("Joined room: %s (host=%s)" % [room_id_edit.text, r.get("host_uid", "")])
	)
	client.player_joined.connect(func(d): _log("Player joined: %s" % str(d)))
	client.player_left.connect(func(d): _log("Player left: %s" % str(d)))
	client.player_ready_changed.connect(func(d): _log("Ready changed: %s" % str(d)))
	client.host_migrated.connect(func(d): _log("Host migrated: %s" % str(d)))
	client.match_found.connect(func(r): _log("Match found: %s" % str(r.get("room_id", ""))))
	client.relay_data_received.connect(func(m): _log("Relay from %s: %s" % [m.get("from_uid", ""), str(m.get("body", ""))]))
	client.force_kicked.connect(func(c, r): _log("FORCE KICKED %d: %s" % [c, r]))
	client.error_occurred.connect(func(c, m): _log("Error %d: %s" % [c, m]))

	$VBox/AuthRow/BtnGuest.pressed.connect(func(): _configure(); client.login_guest("godot_dev_" + str(OS.get_unique_id()).sha256_text().substr(0, 10)))
	$VBox/AuthRow/BtnRegister.pressed.connect(func(): _configure(); client.register_account(user_edit.text, pass_edit.text))
	$VBox/AuthRow/BtnLogin.pressed.connect(func(): _configure(); client.login_password(user_edit.text, pass_edit.text))
	$VBox/ProviderRow/BtnFetchCfg.pressed.connect(func(): _configure(); client.fetch_multiplayer_config())
	$VBox/ProviderRow/BtnSelfHosted.pressed.connect(func(): client.switch_provider(CurrentGameClient.PROVIDER_CURRENTGAME))
	$VBox/ProviderRow/BtnPhoton.pressed.connect(func(): client.switch_provider(CurrentGameClient.PROVIDER_PHOTON))
	$VBox/RoomRow/BtnCreate.pressed.connect(func(): client.create_room(room_name_edit.text, "default", 4))
	$VBox/RoomRow/BtnJoin.pressed.connect(func(): client.join_room(room_id_edit.text))
	$VBox/RoomRow/BtnList.pressed.connect(func(): client.list_rooms())
	$VBox/RoomRow/BtnLeave.pressed.connect(func(): client.leave_room())
	$VBox/ActionRow/BtnRelay.pressed.connect(func(): client.send_relay_json(JSON.stringify({"msg": relay_edit.text})))
	$VBox/ActionRow/BtnReady.pressed.connect(func():
		_is_ready = not _is_ready
		client.set_ready(_is_ready)
	)
	$VBox/ActionRow/BtnMatch.pressed.connect(func(): client.start_matchmaking("default", 2))
	_log("Ready. Configure URL/Secret and login.")

func _process(_delta: float) -> void:
	if client != null:
		client.poll()

func _configure() -> void:
	client.configure(base_url_edit.text.strip_edges(), game_id_edit.text.strip_edges(), app_secret_edit.text.strip_edges())

func _log(msg: String) -> void:
	log_view.append_text("[%s] %s\n" % [Time.get_time_string_from_system(), msg])
