#include "gdext/currentgame_client.hpp"
#include <godot_cpp/classes/json.hpp>
#include <godot_cpp/core/class_db.hpp>

namespace godot {

namespace {
String std_to_gd(const std::string& s) {
    return String::utf8(s.c_str(), static_cast<int>(s.size()));
}

std::string gd_to_std(const String& s) {
    CharString utf8 = s.utf8();
    return std::string(utf8.get_data(), static_cast<size_t>(utf8.length()));
}

Variant json_to_variant(const nlohmann::json& j) {
    std::string dumped = j.dump();
    return JSON::parse_string(std_to_gd(dumped));
}
} // namespace

void CurrentGameClient::_bind_methods() {
    ClassDB::bind_method(D_METHOD("configure", "base_url", "game_id", "app_secret", "client_version", "channel", "enable_hmac"),
        &CurrentGameClient::configure, DEFVAL("1.0.0"), DEFVAL("default"), DEFVAL(true));
    ClassDB::bind_method(D_METHOD("set_offline_config_json", "json_str"), &CurrentGameClient::set_offline_config_json);
    ClassDB::bind_method(D_METHOD("clear_offline_config"), &CurrentGameClient::clear_offline_config);

    ClassDB::bind_method(D_METHOD("register_account", "username", "password", "nickname"), &CurrentGameClient::register_account, DEFVAL(""));
    ClassDB::bind_method(D_METHOD("login_password", "username", "password"), &CurrentGameClient::login_password);
    ClassDB::bind_method(D_METHOD("login_guest", "device_id", "nickname"), &CurrentGameClient::login_guest, DEFVAL(""));
    ClassDB::bind_method(D_METHOD("login_oauth", "provider", "token"), &CurrentGameClient::login_oauth);
    ClassDB::bind_method(D_METHOD("refresh_token"), &CurrentGameClient::refresh_token);
    ClassDB::bind_method(D_METHOD("fetch_multiplayer_config"), &CurrentGameClient::fetch_multiplayer_config);
    ClassDB::bind_method(D_METHOD("validate_rpc", "action", "payload_json"), &CurrentGameClient::validate_rpc);

    ClassDB::bind_method(D_METHOD("switch_provider", "provider_type"), &CurrentGameClient::switch_provider);
    ClassDB::bind_method(D_METHOD("disconnect_mp"), &CurrentGameClient::disconnect_mp);
    ClassDB::bind_method(D_METHOD("list_rooms", "mode", "limit"), &CurrentGameClient::list_rooms, DEFVAL(""), DEFVAL(50));
    ClassDB::bind_method(D_METHOD("create_room", "name", "mode", "max_players", "password", "is_public"),
        &CurrentGameClient::create_room, DEFVAL("default"), DEFVAL(4), DEFVAL(""), DEFVAL(true));
    ClassDB::bind_method(D_METHOD("join_room", "room_id", "password"), &CurrentGameClient::join_room, DEFVAL(""));
    ClassDB::bind_method(D_METHOD("leave_room"), &CurrentGameClient::leave_room);
    ClassDB::bind_method(D_METHOD("set_ready", "ready"), &CurrentGameClient::set_ready);
    ClassDB::bind_method(D_METHOD("start_matchmaking", "mode", "max_players"), &CurrentGameClient::start_matchmaking, DEFVAL("default"), DEFVAL(2));
    ClassDB::bind_method(D_METHOD("cancel_matchmaking"), &CurrentGameClient::cancel_matchmaking);
    ClassDB::bind_method(D_METHOD("transfer_host", "target_uid"), &CurrentGameClient::transfer_host);
    ClassDB::bind_method(D_METHOD("send_relay_json", "body_json", "target", "channel"),
        &CurrentGameClient::send_relay_json, DEFVAL("all"), DEFVAL(""));

    ClassDB::bind_method(D_METHOD("poll", "max_events"), &CurrentGameClient::poll, DEFVAL(128));
    ClassDB::bind_method(D_METHOD("is_logged_in"), &CurrentGameClient::is_logged_in);
    ClassDB::bind_method(D_METHOD("is_mp_connected"), &CurrentGameClient::is_mp_connected);
    ClassDB::bind_method(D_METHOD("get_uid"), &CurrentGameClient::get_uid);
    ClassDB::bind_method(D_METHOD("get_active_provider"), &CurrentGameClient::get_active_provider);

    BIND_CONSTANT(PROVIDER_CURRENTGAME);
    BIND_CONSTANT(PROVIDER_PHOTON);

    ADD_SIGNAL(MethodInfo("logged_in", PropertyInfo(Variant::DICTIONARY, "session")));
    ADD_SIGNAL(MethodInfo("auth_error", PropertyInfo(Variant::INT, "code"), PropertyInfo(Variant::STRING, "message")));
    ADD_SIGNAL(MethodInfo("config_loaded", PropertyInfo(Variant::DICTIONARY, "config")));
    ADD_SIGNAL(MethodInfo("provider_switched", PropertyInfo(Variant::INT, "provider_type"), PropertyInfo(Variant::STRING, "name")));
    ADD_SIGNAL(MethodInfo("connected", PropertyInfo(Variant::STRING, "provider")));
    ADD_SIGNAL(MethodInfo("disconnected", PropertyInfo(Variant::STRING, "reason")));
    ADD_SIGNAL(MethodInfo("room_list_received", PropertyInfo(Variant::ARRAY, "rooms")));
    ADD_SIGNAL(MethodInfo("room_joined", PropertyInfo(Variant::DICTIONARY, "room")));
    ADD_SIGNAL(MethodInfo("room_updated", PropertyInfo(Variant::DICTIONARY, "room")));
    ADD_SIGNAL(MethodInfo("room_left", PropertyInfo(Variant::STRING, "room_id")));
    ADD_SIGNAL(MethodInfo("player_joined", PropertyInfo(Variant::DICTIONARY, "data")));
    ADD_SIGNAL(MethodInfo("player_left", PropertyInfo(Variant::DICTIONARY, "data")));
    ADD_SIGNAL(MethodInfo("player_ready_changed", PropertyInfo(Variant::DICTIONARY, "data")));
    ADD_SIGNAL(MethodInfo("host_migrated", PropertyInfo(Variant::DICTIONARY, "data")));
    ADD_SIGNAL(MethodInfo("match_found", PropertyInfo(Variant::DICTIONARY, "room")));
    ADD_SIGNAL(MethodInfo("relay_data_received", PropertyInfo(Variant::DICTIONARY, "message")));
    ADD_SIGNAL(MethodInfo("force_kicked", PropertyInfo(Variant::INT, "code"), PropertyInfo(Variant::STRING, "reason")));
    ADD_SIGNAL(MethodInfo("rpc_responded", PropertyInfo(Variant::DICTIONARY, "result")));
    ADD_SIGNAL(MethodInfo("error_occurred", PropertyInfo(Variant::INT, "code"), PropertyInfo(Variant::STRING, "message")));
}

void CurrentGameClient::configure(
    const String& base_url,
    const String& game_id,
    const String& app_secret,
    const String& client_version,
    const String& channel,
    bool enable_hmac
) {
    cg::HttpConfig cfg;
    cfg.base_url = gd_to_std(base_url);
    cfg.game_id = gd_to_std(game_id);
    cfg.app_secret = gd_to_std(app_secret);
    cfg.client_version = gd_to_std(client_version);
    cfg.channel = gd_to_std(channel);
    cfg.enable_hmac = enable_hmac;
    client_.configure(cfg);
}

void CurrentGameClient::set_offline_config_json(const String& json_str) {
    auto j = nlohmann::json::parse(gd_to_std(json_str), nullptr, false);
    if (!j.is_discarded() && j.is_object()) {
        client_.set_offline_config(j);
    }
}

void CurrentGameClient::clear_offline_config() { client_.clear_offline_config(); }

void CurrentGameClient::register_account(const String& username, const String& password, const String& nickname) {
    client_.register_account(gd_to_std(username), gd_to_std(password), gd_to_std(nickname));
}

void CurrentGameClient::login_password(const String& username, const String& password) {
    client_.login_password(gd_to_std(username), gd_to_std(password));
}

void CurrentGameClient::login_guest(const String& device_id, const String& nickname) {
    client_.login_guest(gd_to_std(device_id), gd_to_std(nickname));
}

void CurrentGameClient::login_oauth(const String& provider, const String& token) {
    client_.login_oauth(gd_to_std(provider), gd_to_std(token));
}

void CurrentGameClient::refresh_token() { client_.refresh_token(); }
void CurrentGameClient::fetch_multiplayer_config() { client_.fetch_multiplayer_config(); }

void CurrentGameClient::validate_rpc(const String& action, const String& payload_json) {
    auto j = nlohmann::json::parse(gd_to_std(payload_json), nullptr, false);
    if (j.is_discarded()) j = nlohmann::json::object();
    client_.validate_rpc(gd_to_std(action), j);
}

void CurrentGameClient::switch_provider(int provider_type) {
    auto kind = (provider_type == PROVIDER_PHOTON) ? cg::ProviderKind::Photon : cg::ProviderKind::CurrentGame;
    client_.switch_provider(kind);
}

void CurrentGameClient::disconnect_mp() { client_.disconnect(); }
void CurrentGameClient::list_rooms(const String& mode, int limit) { client_.list_rooms(gd_to_std(mode), limit); }

void CurrentGameClient::create_room(const String& name, const String& mode, int max_players, const String& password, bool is_public) {
    client_.create_room({
        {"name", gd_to_std(name)},
        {"mode", gd_to_std(mode)},
        {"max_players", max_players},
        {"password", gd_to_std(password)},
        {"is_public", is_public}
    });
}

void CurrentGameClient::join_room(const String& room_id, const String& password) {
    client_.join_room(gd_to_std(room_id), gd_to_std(password));
}

void CurrentGameClient::leave_room() { client_.leave_room(); }
void CurrentGameClient::set_ready(bool ready) { client_.set_ready(ready); }
void CurrentGameClient::start_matchmaking(const String& mode, int max_players) { client_.start_matchmaking(gd_to_std(mode), max_players); }
void CurrentGameClient::cancel_matchmaking() { client_.cancel_matchmaking(); }
void CurrentGameClient::transfer_host(const String& target_uid) { client_.transfer_host(gd_to_std(target_uid)); }

void CurrentGameClient::send_relay_json(const String& body_json, const String& target, const String& channel) {
    auto j = nlohmann::json::parse(gd_to_std(body_json), nullptr, false);
    if (j.is_discarded()) j = gd_to_std(body_json);
    client_.send_relay(j, gd_to_std(target), gd_to_std(channel));
}

int CurrentGameClient::poll(int max_events) {
    auto events = client_.poll_events(static_cast<size_t>(max_events > 0 ? max_events : 128));
    for (const auto& ev : events) {
        if (ev.type == "logged_in") emit_signal("logged_in", json_to_variant(ev.data));
        else if (ev.type == "auth_error") emit_signal("auth_error", ev.code, std_to_gd(ev.message));
        else if (ev.type == "config_loaded") emit_signal("config_loaded", json_to_variant(ev.data));
        else if (ev.type == "provider_switched") emit_signal("provider_switched", ev.code, std_to_gd(ev.message));
        else if (ev.type == "connected") emit_signal("connected", std_to_gd(ev.message));
        else if (ev.type == "disconnected") emit_signal("disconnected", std_to_gd(ev.message));
        else if (ev.type == "room_list_received") emit_signal("room_list_received", json_to_variant(ev.data));
        else if (ev.type == "room_joined") emit_signal("room_joined", json_to_variant(ev.data));
        else if (ev.type == "room_updated") emit_signal("room_updated", json_to_variant(ev.data));
        else if (ev.type == "room_left") emit_signal("room_left", std_to_gd(ev.data.value("room_id", "")));
        else if (ev.type == "player_joined") emit_signal("player_joined", json_to_variant(ev.data));
        else if (ev.type == "player_left") emit_signal("player_left", json_to_variant(ev.data));
        else if (ev.type == "player_ready_changed") emit_signal("player_ready_changed", json_to_variant(ev.data));
        else if (ev.type == "host_migrated") emit_signal("host_migrated", json_to_variant(ev.data));
        else if (ev.type == "match_found") emit_signal("match_found", json_to_variant(ev.data));
        else if (ev.type == "relay_data_received") emit_signal("relay_data_received", json_to_variant(ev.data));
        else if (ev.type == "force_kicked") emit_signal("force_kicked", ev.code, std_to_gd(ev.message));
        else if (ev.type == "rpc_responded") emit_signal("rpc_responded", json_to_variant(ev.data));
        else if (ev.type == "error_occurred") emit_signal("error_occurred", ev.code, std_to_gd(ev.message));
    }
    return static_cast<int>(events.size());
}

bool CurrentGameClient::is_logged_in() const { return client_.is_logged_in(); }
bool CurrentGameClient::is_mp_connected() const { return client_.is_mp_connected(); }
String CurrentGameClient::get_uid() const { return std_to_gd(client_.get_uid()); }
int CurrentGameClient::get_active_provider() const { return client_.get_active_provider_kind(); }

} // namespace godot
