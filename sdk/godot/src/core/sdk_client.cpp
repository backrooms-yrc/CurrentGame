#include "core/sdk_client.hpp"
#include "core/currentgame_provider.hpp"
#include "core/photon_provider.hpp"

namespace cg {

SdkClient::SdkClient() : http_(HttpConfig{}) {}

SdkClient::~SdkClient() {
    disconnect();
}

void SdkClient::configure(const HttpConfig& cfg) {
    std::lock_guard<std::mutex> lock(mu_);
    cfg_ = cfg;
    http_.set_config(cfg);
}

void SdkClient::set_offline_config(const nlohmann::json& cfg) {
    std::lock_guard<std::mutex> lock(mu_);
    offline_config_ = cfg;
}

void SdkClient::clear_offline_config() {
    std::lock_guard<std::mutex> lock(mu_);
    offline_config_ = nlohmann::json();
}

void SdkClient::handle_auth_result(const HttpResult& res) {
    if (!res.ok) {
        queue_.push({"auth_error", res.code, res.msg, res.data});
        return;
    }
    {
        std::lock_guard<std::mutex> lock(mu_);
        session_ = res.data;
        http_.set_access_token(session_.value("access_token", ""));
    }
    queue_.push({"logged_in", 0, "ok", res.data});
}

void SdkClient::register_account(const std::string& username, const std::string& password, const std::string& nickname) {
    std::string gid;
    { std::lock_guard<std::mutex> lock(mu_); gid = cfg_.game_id; }
    http_.request_async("POST", "/v1/auth/register", {
        {"game_id", gid}, {"username", username}, {"password", password}, {"nickname", nickname}
    }, false, true, [this](HttpResult r) { handle_auth_result(r); });
}

void SdkClient::login_password(const std::string& username, const std::string& password) {
    std::string gid;
    { std::lock_guard<std::mutex> lock(mu_); gid = cfg_.game_id; }
    http_.request_async("POST", "/v1/auth/login/password", {
        {"game_id", gid}, {"username", username}, {"password", password}
    }, false, true, [this](HttpResult r) { handle_auth_result(r); });
}

void SdkClient::login_guest(const std::string& device_id, const std::string& nickname) {
    std::string gid;
    { std::lock_guard<std::mutex> lock(mu_); gid = cfg_.game_id; }
    http_.request_async("POST", "/v1/auth/login/guest", {
        {"game_id", gid}, {"device_id", device_id}, {"platform", "godot"}, {"nickname", nickname}
    }, false, true, [this](HttpResult r) { handle_auth_result(r); });
}

void SdkClient::login_oauth(const std::string& provider, const std::string& token) {
    std::string gid;
    { std::lock_guard<std::mutex> lock(mu_); gid = cfg_.game_id; }
    http_.request_async("POST", "/v1/auth/login/oauth", {
        {"game_id", gid}, {"provider", provider}, {"token", token}
    }, false, true, [this](HttpResult r) { handle_auth_result(r); });
}

void SdkClient::refresh_token() {
    std::string rft;
    { std::lock_guard<std::mutex> lock(mu_); rft = session_.is_object() ? session_.value("refresh_token", "") : ""; }
    http_.request_async("POST", "/v1/auth/token/refresh", {
        {"refresh_token", rft}
    }, false, true, [this](HttpResult r) { handle_auth_result(r); });
}

void SdkClient::fetch_multiplayer_config() {
    HttpConfig cfg;
    nlohmann::json off;
    {
        std::lock_guard<std::mutex> lock(mu_);
        cfg = cfg_;
        off = offline_config_;
    }
    if (off.is_object() && !off.empty()) {
        { std::lock_guard<std::mutex> lock(mu_); last_config_ = off; }
        queue_.push({"config_loaded", 0, "offline", off});
        return;
    }
    std::string path = "/v1/multiplayer/config?game_id=" + cfg.game_id +
                       "&version=" + cfg.client_version +
                       "&channel=" + cfg.channel;
    http_.request_async("GET", path, nlohmann::json(), true, false, [this](HttpResult res) {
        if (!res.ok) {
            queue_.push({"error_occurred", res.code, res.msg, res.data});
            return;
        }
        { std::lock_guard<std::mutex> lock(mu_); last_config_ = res.data; }
        queue_.push({"config_loaded", 0, "ok", res.data});
    });
}

void SdkClient::validate_rpc(const std::string& action, const nlohmann::json& payload) {
    http_.request_async("POST", "/v1/rpc/validate", {
        {"action", action}, {"payload", payload}
    }, true, true, [this](HttpResult res) {
        if (!res.ok) {
            queue_.push({"error_occurred", res.code, res.msg, res.data});
            return;
        }
        queue_.push({"rpc_responded", 0, "ok", res.data});
    });
}

void SdkClient::switch_provider(ProviderKind kind) {
    nlohmann::json sess, cfg;
    {
        std::lock_guard<std::mutex> lock(mu_);
        sess = session_;
        cfg = last_config_.is_object() ? last_config_ : offline_config_;
        if (provider_) {
            provider_->disconnect();
            provider_.reset();
        }
        if (kind == ProviderKind::Photon) {
            provider_ = std::make_unique<PhotonProvider>(queue_);
        } else {
            provider_ = std::make_unique<CurrentGameProvider>(queue_);
        }
    }
    queue_.push({"provider_switched", static_cast<int>(kind), kind == ProviderKind::Photon ? "photon" : "currentgame", {}});
    provider_->connect(sess, cfg);
}

void SdkClient::disconnect() {
    std::lock_guard<std::mutex> lock(mu_);
    if (provider_) {
        provider_->disconnect();
        provider_.reset();
    }
}

void SdkClient::list_rooms(const std::string& mode, int limit) {
    std::lock_guard<std::mutex> lock(mu_);
    if (provider_) provider_->list_rooms(mode, limit);
}

void SdkClient::create_room(const nlohmann::json& options) {
    std::lock_guard<std::mutex> lock(mu_);
    if (provider_) provider_->create_room(options);
}

void SdkClient::join_room(const std::string& room_id, const std::string& password) {
    std::lock_guard<std::mutex> lock(mu_);
    if (provider_) provider_->join_room(room_id, password);
}

void SdkClient::leave_room() {
    std::lock_guard<std::mutex> lock(mu_);
    if (provider_) provider_->leave_room();
}

void SdkClient::set_ready(bool ready) {
    std::lock_guard<std::mutex> lock(mu_);
    if (provider_) provider_->set_ready(ready);
}

void SdkClient::start_matchmaking(const std::string& mode, int max_players) {
    std::lock_guard<std::mutex> lock(mu_);
    if (provider_) provider_->start_matchmaking(mode, max_players);
}

void SdkClient::cancel_matchmaking() {
    std::lock_guard<std::mutex> lock(mu_);
    if (provider_) provider_->cancel_matchmaking();
}

void SdkClient::transfer_host(const std::string& target_uid) {
    std::lock_guard<std::mutex> lock(mu_);
    if (provider_) provider_->transfer_host(target_uid);
}

void SdkClient::send_relay(const nlohmann::json& body, const std::string& target, const std::string& channel) {
    std::lock_guard<std::mutex> lock(mu_);
    if (provider_) provider_->send_relay(body, target, channel);
}

std::vector<SdkEvent> SdkClient::poll_events(size_t max_count) {
    return queue_.drain(max_count);
}

bool SdkClient::is_logged_in() const {
    std::lock_guard<std::mutex> lock(mu_);
    return session_.is_object() && !session_.value("access_token", "").empty();
}

bool SdkClient::is_mp_connected() const {
    std::lock_guard<std::mutex> lock(mu_);
    return provider_ && provider_->is_connected();
}

std::string SdkClient::get_uid() const {
    std::lock_guard<std::mutex> lock(mu_);
    return session_.is_object() ? session_.value("uid", "") : "";
}

int SdkClient::get_active_provider_kind() const {
    std::lock_guard<std::mutex> lock(mu_);
    return provider_ ? static_cast<int>(provider_->kind()) : -1;
}

} // namespace cg
