declare global {
    interface Window {
        isMobileApp?: boolean;
        isSaved?: boolean;
        ReactNativeWebView: { postMessage: (message: string) => void };
    }
}

export const IsMobileApp = () => {
    return window.isMobileApp;
};

export const IsSaved = () => {
    if (IsMobileApp()) return window.isSaved;
};

export const PostMessage = (message: string) => {
    if (IsMobileApp()) {
        window.ReactNativeWebView.postMessage(message);
    }
};

export const SaveURL = () => {
    PostMessage("save-ip");
};

export const UnsaveURL = () => {
    PostMessage("unsave-ip");
};
