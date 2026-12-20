#pragma once
#include "core/sdk_client.hpp"
#include <godot_cpp/classes/ref_counted.hpp>
#include <godot_cpp/variant/dictionary.hpp>
#include <godot_cpp/variant/string.hpp>

namespace godot {

class CurrentGameClient : public RefCounted {
    GDCLASS(CurrentGameClient, RefCounted)

protected:
    static void _bind_methods();

public:
    enum ProviderType {
        PROVIDER_CURRENTGAME = 0,
        PROVIDER_PHOTON = 1
    };

    CurrentGameClient() = default;
    ~CurrentGameClient() override = default;

    void configure(
        const String& base_url,
        const String& game_id,
        const String& app_secret,
        const String& client_version = "1.0.0",
        const String& channel = "default",
        bool enable_hmac = true
    );
    void set_offline_config_json(const String& json_str);
    void clear_offline_config();

    void register_account(const String& username, const String& password, const String& nickname = "");
    void login_password(const String& username, const String& password);
    void login_guest(const String& device_id, const String& nickname = "");
    void login_oauth(const String& provider, const String& token);
    void refresh_token();
    void fetch_multiplayer_config();
    void validate_rpc(const String& action, const String& payload_json);

    void switch_provider(int provider_type);
    void disconnect_mp();
    void list_rooms(const String& mode = "", int limit = 50);
    void create_room(const String& name, const String& mode = "default", int max_players = 4, const String& password = "", bool is_public = true);
    void join_room(const String& room_id, const String& password = "");
    void leave_room();
    void set_ready(bool ready);
    void start_matchmaking(const String& mode = "default", int max_players = 2);
    void cancel_matchmaking();
    void transfer_host(const String& target_uid);
    void send_relay_json(const String& body_json, const String& target = "all", const String& channel = "");

    int poll(int max_events = 128);
    bool is_logged_in() const;
    bool is_mp_connected() const;
    String get_uid() const;
    int get_active_provider() const;

private:
    cg::SdkClient client_;
};

} // namespace godot
