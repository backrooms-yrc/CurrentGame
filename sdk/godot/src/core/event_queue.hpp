#pragma once
#include <deque>
#include <mutex>
#include <string>
#include <vector>
#include <nlohmann/json.hpp>

namespace cg {

struct SdkEvent {
    std::string type;
    int code = 0;
    std::string message;
    nlohmann::json data = nlohmann::json::object();
};

class EventQueue {
public:
    void push(SdkEvent ev) {
        std::lock_guard<std::mutex> lock(mu_);
        queue_.push_back(std::move(ev));
    }

    std::vector<SdkEvent> drain(size_t max_count = 128) {
        std::vector<SdkEvent> out;
        std::lock_guard<std::mutex> lock(mu_);
        while (!queue_.empty() && out.size() < max_count) {
            out.push_back(std::move(queue_.front()));
            queue_.pop_front();
        }
        return out;
    }

    size_t size() const {
        std::lock_guard<std::mutex> lock(mu_);
        return queue_.size();
    }

private:
    mutable std::mutex mu_;
    std::deque<SdkEvent> queue_;
};

} // namespace cg
