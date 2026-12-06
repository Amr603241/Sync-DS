angular.module('syncthing.core')
    .directive('validDeviceid', function ($http, $timeout) {
        return {
            require: 'ngModel',
            link: function (scope, elm, attrs, ctrl) {
                var pendingTimer = null;
                var requestSeq = 0;

                function normalizeDeviceID(raw) {
                    if (!raw || typeof raw !== 'string') {
                        return '';
                    }
                    return raw.replace(/[\s\r\n]+/g, '').toUpperCase();
                }

                function scheduleValidation(rawValue) {
                    if (pendingTimer) {
                        $timeout.cancel(pendingTimer);
                        pendingTimer = null;
                    }

                    var idStr = normalizeDeviceID(rawValue);
                    if (!idStr) {
                        ctrl.$setValidity('validDeviceid', true);
                        ctrl.$setValidity('unique', true);
                        scope.deviceIdStatus = 'empty';
                        return;
                    }

                    if (scope.myID && idStr === normalizeDeviceID(scope.myID)) {
                        ctrl.$setValidity('validDeviceid', true);
                        ctrl.$setValidity('unique', false);
                        scope.deviceIdStatus = 'duplicate';
                        return;
                    }

                    scope.deviceIdStatus = 'checking';
                    var seq = ++requestSeq;

                    pendingTimer = $timeout(function () {
                        $http.get(urlbase + '/svc/deviceid?id=' + encodeURIComponent(idStr)).success(function (resp) {
                            if (seq !== requestSeq) {
                                return;
                            }
                            var isValid = !resp.error;
                            var isUnique = !isValid || !(scope.devices && scope.devices.hasOwnProperty(resp.id));

                            ctrl.$setValidity('validDeviceid', isValid);
                            ctrl.$setValidity('unique', isUnique);

                            if (!isValid) {
                                scope.deviceIdStatus = 'invalid';
                            } else if (!isUnique) {
                                scope.deviceIdStatus = 'duplicate';
                            } else {
                                scope.deviceIdStatus = 'valid';
                            }
                        }).error(function () {
                            if (seq !== requestSeq) {
                                return;
                            }
                            ctrl.$setValidity('validDeviceid', false);
                            scope.deviceIdStatus = 'invalid';
                        });
                    }, 180);
                }

                ctrl.$parsers.unshift(function (viewValue) {
                    var cleaned = normalizeDeviceID(viewValue);
                    if (typeof viewValue === 'string' && cleaned !== viewValue) {
                        ctrl.$setViewValue(cleaned);
                        ctrl.$render();
                    }
                    scheduleValidation(cleaned);
                    return cleaned;
                });

                ctrl.$formatters.push(function (modelValue) {
                    scheduleValidation(modelValue);
                    return modelValue;
                });

                scope.$on('$destroy', function () {
                    if (pendingTimer) {
                        $timeout.cancel(pendingTimer);
                    }
                });
            }
        };
    });
